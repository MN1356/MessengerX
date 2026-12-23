#include "backend.h"

#include <bb/AbstractBpsEventHandler>
#include <bb/ImageData>
#include <bb/PixelFormat>
#include <bb/platform/Notification>
#include <bb/platform/NotificationApplicationSettings>
#include <bb/platform/NotificationDialog>
#include <bb/platform/NotificationGlobalSettings>
#include <bb/platform/NotificationMode>
#include <bb/platform/NotificationPolicy>
#include <bb/platform/NotificationType>
#include <bb/system/InvokeRequest>
#include <bb/system/SystemUiButton>
#include <bps/sensor.h>
#include <QDateTime>
#include <QDebug>
#include <QFile>
#include <QNetworkReply>
#include <QTimer>
#include <QUrl>

#include <cstring>

class BpsProximityMonitor : public QObject, public bb::AbstractBpsEventHandler
{
public:
    explicit BpsProximityMonitor(Backend *owner)
        : QObject(owner), m_owner(owner), m_active(false), m_lastNear(false),
          m_minProx(999.0f), m_maxProxSeen(0.0f), m_minNorm(999.0f), m_maxNorm(0.0f), m_loggedInit(false) {}

    virtual ~BpsProximityMonitor() {
        stop();
    }

    bool start() {
        if (m_active) {
            return true;
        }
        if (!sensor_is_supported(SENSOR_TYPE_PROXIMITY)) {
            return false;
        }
        sensor_set_skip_duplicates(SENSOR_TYPE_PROXIMITY, true);
        if (sensor_request_events(SENSOR_TYPE_PROXIMITY) != BPS_SUCCESS) {
            return false;
        }
        subscribe(sensor_get_domain());
        m_lastNear = false;
        m_minProx = 999.0f;
        m_maxProxSeen = 0.0f;
        m_minNorm = 999.0f;
        m_maxNorm = 0.0f;
        m_loggedInit = false;
        m_active = true;
        return true;
    }

    void stop() {
        if (!m_active) {
            return;
        }
        if (m_loggedInit) {
            qDebug() << "[CallProximity] stop minProx=" << m_minProx << "maxProx=" << m_maxProxSeen
                     << "minNorm=" << m_minNorm << "maxNorm=" << m_maxNorm;
        }
        unsubscribe(sensor_get_domain());
        sensor_stop_events(SENSOR_TYPE_PROXIMITY);
        m_lastNear = false;
        m_maxProxSeen = 0.0f;
        m_loggedInit = false;
        m_active = false;
    }

    virtual void event(bps_event_t *event) {
        if (!m_active || !event || !m_owner) {
            return;
        }
        if (bps_event_get_domain(event) != sensor_get_domain() ||
            bps_event_get_code(event) != SENSOR_PROXIMITY_READING) {
            return;
        }
        const float norm = sensor_event_get_proximity_normalized(event);
        const float prox = sensor_event_get_proximity(event);
        if (!m_loggedInit) {
            m_loggedInit = true;
            qDebug() << "[CallProximity] init prox=" << prox << "norm=" << norm;
        }
        if (prox == prox) {
            if (prox < m_minProx) m_minProx = prox;
            if (prox > m_maxProxSeen) m_maxProxSeen = prox;
        }
        if (norm == norm) {
            if (norm < m_minNorm) m_minNorm = norm;
            if (norm > m_maxNorm) m_maxNorm = norm;
        }
        // Measured on BB10: flat=prox 1.2 (norm 0.95), in-hand=prox 2.7 (norm 0.89), close hand=prox 8.8 (norm 0.65).
        bool next = m_lastNear;
        if (norm == norm) {
            if (!m_lastNear && norm <= 0.40f) {
                next = true;
            } else if (m_lastNear && norm >= 0.55f) {
                next = false;
            }
        } else if (prox == prox) {
            next = (prox >= 15.0f);
        }
        if (next != m_lastNear) {
            m_lastNear = next;
            qDebug() << "[CallProximity] state near=" << next << "prox=" << prox << "norm=" << norm;
        }
        m_owner->onProximityChanged(m_lastNear);
    }

private:
    Backend *m_owner;
    bool m_active;
    bool m_lastNear;
    float m_minProx;
    float m_maxProxSeen;
    float m_minNorm;
    float m_maxNorm;
    bool m_loggedInit;
};

void Backend::updateCallProximity()
{
    const bool need = !m_shuttingDown && m_appFullscreen && m_callSheetOpen &&
                      !m_callMinimized && !m_callSpeaker && m_callType != "video" &&
                      m_callState == "connected";
    if (need) {
        if (!m_callProximity) {
            m_callProximity = new BpsProximityMonitor(this);
        }
        m_callProximity->start();
    } else {
        if (m_callProximity) {
            m_callProximity->stop();
        }
        if (m_callProximityNear) {
            m_callProximityNear = false;
            emit callChanged();
        }
    }
}

void Backend::onProximityChanged(bool near)
{
    const bool allow = !m_shuttingDown && m_appFullscreen && m_callSheetOpen &&
                       !m_callMinimized && !m_callSpeaker && m_callType != "video" &&
                       m_callState == "connected";
    const bool next = allow ? near : false;
    if (m_callProximityNear != next) {
        m_callProximityNear = next;
        qDebug() << "[CallProximity] near=" << next;
        emit callChanged();
    }
}

void Backend::setCallSheetOpen(bool open)
{
    if (m_callSheetOpen != open) {
        m_callSheetOpen = open;
        updateCallProximity();
    }
}

void Backend::startCall(const QString &callType)
{
    if (m_activeThreadId.isEmpty() || !m_activeThreadCanCall || callActive()) {
        return;
    }
    const QString ct = (callType.trimmed().toLower() == "video") ? QString("video") : QString("voice");
    m_callMuted = false;
    m_callCameraEnabled = true;
    m_callSpeaker = false;
    m_callMinimized = false;
    m_callSeconds = 0;
    m_callDurationTimer->stop();
    m_callAudio->setMuted(false);
    m_callAudio->setSpeaker(false);
    m_callState = "calling";
    m_callCallerName = m_activeThreadName;
    m_callCallerAvatarUrl = m_activeThreadAvatarUrl;
    m_callType = ct;
    emit callChanged();
    updateCallProximity();
    m_callAudio->startTone(false);
    if (ct == "video") {
        m_callVideo->startPreview();
    }

    QVariantMap body;
    body.insert("thread_id", m_activeThreadId);
    body.insert("call_type", ct);
    QNetworkReply *reply = postJson("/call/start", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onStartCallFinished()));
}

void Backend::onStartCallFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[call/start] failed:" << err;
        }
        stopCallMedia();
        m_callState.clear();
        m_callCallerName.clear();
        m_callCallerAvatarUrl.clear();
        m_callType.clear();
        updateCallProximity();
        emit callChanged();
        emit toast(trKey("toastCallFailed"));
        return;
    }

    QVariantMap m = v.toMap();
    QString st = m.value("state").toString();
    if (!st.isEmpty() && m_callState == "calling") {
        m_callState = st;
        emit callChanged();
        updateCallProximity();
    }
}

void Backend::acceptCall()
{
    dismissIncomingCallDialog();
    m_callMuted = false;
    m_callCameraEnabled = true;
    m_callSpeaker = false;
    m_callMinimized = false;
    m_callSeconds = 0;
    m_callDurationTimer->stop();
    m_callAudio->setMuted(false);
    m_callAudio->setSpeaker(false);
    m_callAudio->stopPlayback();
    m_callState = "connecting";
    emit callChanged();
    updateCallProximity();
    QNetworkReply *reply = postJson("/call/accept", QVariantMap());
    connect(reply, SIGNAL(finished()), this, SLOT(onAcceptCallFinished()));
}

void Backend::onAcceptCallFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[call/accept] failed:" << err;
        }
        stopCallMedia();
        m_callState.clear();
        m_callCallerName.clear();
        m_callCallerAvatarUrl.clear();
        m_callType.clear();
        updateCallProximity();
        emit callChanged();
        emit toast(trKey("toastAnswerFailed"));
        return;
    }

    QVariantMap m = v.toMap();
    m_callState = m.value("state").toString();
    if (m_callState.isEmpty()) {
        m_callState = "connected";
    }
    if (m_callCallerName.isEmpty()) {
        m_callCallerName = m.value("caller_name").toString().trimmed();
        if (m_callCallerName.isEmpty()) {
            m_callCallerName = m.value("caller_id").toString().trimmed();
        }
    }
    if (m_callType.isEmpty()) {
        m_callType = m.value("call_type").toString().trimmed();
        if (m_callType.isEmpty()) {
            m_callType = "voice";
        }
    }
    if (m_callState == "connected" && !m_callDurationTimer->isActive()) {
        m_callSeconds = 0;
        m_callDurationTimer->start();
    }
    emit callChanged();
    updateCallProximity();
    if (!m_callAudio->isCallAudioRunning()) {
        m_callAudio->startPlayback("127.0.0.1", 18080);
    }
    if (m_callType == "video" && !m_callVideo->isRunning()) {
        m_callVideo->startVideo("127.0.0.1", 18080);
    }
}

void Backend::hangupCall()
{
    dismissIncomingCallDialog();
    stopCallMedia();
    m_callDurationTimer->stop();
    m_callSeconds = 0;
    m_callMuted = false;
    m_callCameraEnabled = true;
    m_callSpeaker = false;
    m_callMinimized = false;
    m_callAudio->setMuted(false);
    m_callAudio->setSpeaker(false);
    m_callState.clear();
    m_callCallerName.clear();
    m_callCallerAvatarUrl.clear();
    m_callType.clear();
    updateCallProximity();
    emit callChanged();
    QNetworkReply *reply = postJson("/call/hangup", QVariantMap());
    connect(reply, SIGNAL(finished()), this, SLOT(onHangupCallFinished()));
}

void Backend::setCallMinimized(bool minimized)
{
    if (m_callMinimized != minimized) {
        m_callMinimized = minimized;
        updateCallProximity();
        emit callChanged();
    }
}

void Backend::onCallTick()
{
    if (m_callState == "connected") {
        ++m_callSeconds;
        emit callChanged();
    }
}

void Backend::stopCallMedia()
{
    updateCallProximity();
    if (m_remoteVideoIdleTimer) {
        m_remoteVideoIdleTimer->stop();
    }
    if (m_callAudio) {
        m_callAudio->stopPlayback();
    }
    if (m_callVideo) {
        m_callVideo->stopVideo();
    }
    if (m_hasRemoteVideo || !m_remoteVideoImage.isNull()) {
        m_remoteVideoImage = bb::cascades::Image();
        m_hasRemoteVideo = false;
        emit remoteVideoChanged();
    }
    if (m_hasLocalVideo || !m_localVideoImage.isNull()) {
        m_localVideoImage = bb::cascades::Image();
        m_hasLocalVideo = false;
        emit localVideoChanged();
    }
}

static bb::cascades::Image makeCallImageFromRgbx(const QByteArray &rgbx, int width, int height)
{
    if (width <= 0 || height <= 0 || width > 1280 || height > 720) {
        return bb::cascades::Image();
    }
    const int rowBytes = width * 4;
    if (rgbx.size() != rowBytes * height) {
        return bb::cascades::Image();
    }
    bb::ImageData imgData(bb::PixelFormat::RGBX, width, height);
    unsigned char *dst = imgData.pixels();
    const int stride = imgData.bytesPerLine();
    const char *src = rgbx.constData();
    for (int y = 0; y < height; ++y) {
        std::memcpy(dst + y * stride, src + y * rowBytes, static_cast<size_t>(rowBytes));
    }
    return bb::cascades::Image(imgData);
}

void Backend::onRemoteVideoFrameReady()
{
    if (!m_callVideo) {
        return;
    }
    QByteArray rgbx;
    int width = 0;
    int height = 0;
    if (!m_callVideo->takeLatestFrame(rgbx, width, height)) {
        return;
    }
    bb::cascades::Image img = makeCallImageFromRgbx(rgbx, width, height);
    if (!img.isNull()) {
        m_remoteVideoImage = img;
        m_hasRemoteVideo = true;
        if (m_remoteVideoIdleTimer) {
            m_remoteVideoIdleTimer->start();
        }
        emit remoteVideoChanged();
    }
}

void Backend::onRemoteVideoIdle()
{
    if (m_hasRemoteVideo || !m_remoteVideoImage.isNull()) {
        m_remoteVideoImage = bb::cascades::Image();
        m_hasRemoteVideo = false;
        emit remoteVideoChanged();
    }
}

void Backend::onLocalVideoFrameReady()
{
    if (!m_callVideo || !m_callCameraEnabled) {
        return;
    }
    QByteArray rgbx;
    int width = 0;
    int height = 0;
    if (!m_callVideo->takeLatestLocalFrame(rgbx, width, height)) {
        return;
    }
    bb::cascades::Image img = makeCallImageFromRgbx(rgbx, width, height);
    if (!img.isNull()) {
        m_localVideoImage = img;
        m_hasLocalVideo = true;
        emit localVideoChanged();
    }
}

void Backend::switchCallCamera()
{
    if (m_callVideo) {
        m_callVideo->switchCamera();
    }
}

void Backend::toggleMute()
{
    m_callMuted = !m_callMuted;
    m_callAudio->setMuted(m_callMuted);
    emit callChanged();
    QVariantMap body;
    body.insert("audio_enabled", !m_callMuted);
    QNetworkReply *reply = postJson("/call/media", body);
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
}

void Backend::toggleCamera()
{
    m_callCameraEnabled = !m_callCameraEnabled;
    if (m_callVideo) {
        m_callVideo->setCameraEnabled(m_callCameraEnabled);
    }
    if (!m_callCameraEnabled && (m_hasLocalVideo || !m_localVideoImage.isNull())) {
        m_hasLocalVideo = false;
        m_localVideoImage = bb::cascades::Image();
        emit localVideoChanged();
    }
    emit callChanged();
    QVariantMap body;
    body.insert("video_enabled", m_callCameraEnabled);
    QNetworkReply *reply = postJson("/call/media", body);
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
}

void Backend::upgradeToVideoCall()
{
    if (m_callState != "connected" || m_callType == "video") {
        return;
    }
    m_callType = "video";
    m_callCameraEnabled = true;
    updateCallProximity();
    emit callChanged();
    if (m_callVideo && !m_callVideo->isRunning()) {
        m_callVideo->startVideo("127.0.0.1", 18080);
    }
    QVariantMap body;
    body.insert("video_enabled", true);
    QNetworkReply *reply = postJson("/call/media", body);
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
}

void Backend::toggleSpeaker()
{
    m_callSpeaker = !m_callSpeaker;
    m_callAudio->setSpeaker(m_callSpeaker);
    updateCallProximity();
    emit callChanged();
}

void Backend::onHangupCallFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (reply) {
        reply->deleteLater();
    }
}


static const char *kIncomingCallNotifKey = "incoming_call";

void Backend::dismissIncomingCallDialog()
{
    const QString key = QString::fromLatin1(kIncomingCallNotifKey);
    bb::platform::Notification::clearEffects(key);
    bb::platform::Notification::deleteFromInbox(key);
    const QString legacyKey = QLatin1String("messenger10-incoming-call");
    bb::platform::Notification::clearEffects(legacyKey);
    bb::platform::Notification::deleteFromInbox(legacyKey);
    if (m_hub) {
        m_hub->removeThreadItem(QLatin1String("call_open"));
    }
    m_inLockCallDialog = false;
    if (!m_callNotifDialog) {
        m_callNotifAcceptBtn = 0;
        m_callNotifDeclineBtn = 0;
        return;
    }
    bb::platform::NotificationDialog *dlg = m_callNotifDialog;
    m_callNotifDialog = 0;
    m_callNotifAcceptBtn = 0;
    m_callNotifDeclineBtn = 0;
    dlg->disconnect(this);
    dlg->cancel();
    dlg->deleteLater();
}

void Backend::showIncomingCallDialog(const QString &callerName, const QString &callType)
{
    dismissIncomingCallDialog();
    m_callNotifDialog = new bb::platform::NotificationDialog(this);
    m_callNotifDialog->setTitle(callType == "video"
        ? QString("Incoming video call \u2014 MessengerX")
        : QString("Incoming voice call \u2014 MessengerX"));
    m_callNotifDialog->setBody(callerName.trimmed().isEmpty() ? QString("Messenger call") : callerName.trimmed());
    m_callNotifDialog->setRepeat(true);

    bb::platform::NotificationGlobalSettings gs;
    bb::platform::NotificationApplicationSettings appNotif;
    const bool soundAllowed = appNotif.alertsEnabled() &&
                              gs.mode() != bb::platform::NotificationMode::Silent &&
                              gs.mode() != bb::platform::NotificationMode::Vibrate &&
                              gs.sound() != bb::platform::NotificationPolicy::Deny &&
                              appNotif.sound() != bb::platform::NotificationPolicy::Deny;
    const QString ringPath = HubIntegration::publicAssetPath() + QLatin1String("ringtone.wav");
    if (soundAllowed && QFile::exists(ringPath)) {
        m_callNotifDialog->setSoundUrl(QUrl::fromLocalFile(ringPath));
    }

    m_callNotifAcceptBtn = new bb::system::SystemUiButton("Answer");
    m_callNotifDeclineBtn = new bb::system::SystemUiButton("Decline");

    if (callType == "video") {
        bb::system::InvokeRequest acceptReq;
        acceptReq.setTarget("com.NhatLee.MessengerX");
        acceptReq.setAction("bb.action.OPEN");
        acceptReq.setMimeType("text/plain");
        acceptReq.setData(QByteArray("call_accept"));
        m_callNotifDialog->appendButton(m_callNotifAcceptBtn, acceptReq);
    } else {
        m_callNotifDialog->appendButton(m_callNotifAcceptBtn);
    }
    m_callNotifDialog->appendButton(m_callNotifDeclineBtn);

    connect(m_callNotifDialog, SIGNAL(finished(bb::platform::NotificationResult::Type)),
            this, SLOT(onIncomingCallDialogFinished(bb::platform::NotificationResult::Type)));
    m_callNotifDialog->show();

    bb::system::InvokeRequest openReq;
    openReq.setTarget("com.NhatLee.MessengerX");
    openReq.setAction("bb.action.OPEN");
    openReq.setMimeType("text/plain");
    openReq.setData(QByteArray("call_open"));

    const QString callTitle = callType == "video" ? QString("Incoming video call") : QString("Incoming voice call");
    const QString callBody = callerName.trimmed().isEmpty() ? QString("Messenger call") : callerName.trimmed();
    if (m_hub) {
        m_hub->upsertThreadItem(QLatin1String("call_open"), callTitle, callBody, QDateTime::currentMSecsSinceEpoch(), false);
    }

    bb::platform::Notification notif(QString::fromLatin1(kIncomingCallNotifKey));
    notif.setType(bb::platform::NotificationType::HubOff);
    notif.setIconUrl(QUrl::fromLocalFile(HubIntegration::publicAssetPath() + QLatin1String("ic_hub_in_unread_logo.png")));
    notif.setTitle(callTitle);
    notif.setBody(callBody);
    if (soundAllowed && QFile::exists(ringPath)) {
        notif.setSoundUrl(QUrl::fromLocalFile(ringPath));
    }
    notif.setInvokeRequest(openReq);
    notif.notify();
}

void Backend::showActiveLockCallDialog(const QString &callerName)
{
    dismissIncomingCallDialog();
    m_inLockCallDialog = true;
    m_callNotifDialog = new bb::platform::NotificationDialog(this);
    m_callNotifDialog->setTitle(QString("In call \u2014 MessengerX"));
    m_callNotifDialog->setBody(callerName.trimmed().isEmpty() ? QString("Messenger call") : callerName.trimmed());
    m_callNotifDialog->setRepeat(false);

    m_callNotifAcceptBtn = 0;
    m_callNotifDeclineBtn = new bb::system::SystemUiButton("Hang Up");
    m_callNotifDialog->appendButton(m_callNotifDeclineBtn);

    connect(m_callNotifDialog, SIGNAL(finished(bb::platform::NotificationResult::Type)),
            this, SLOT(onIncomingCallDialogFinished(bb::platform::NotificationResult::Type)));
    m_callNotifDialog->show();
}

void Backend::onIncomingCallDialogFinished(bb::platform::NotificationResult::Type result)
{
    if (!m_callNotifDialog) {
        return;
    }
    bb::system::SystemUiButton *sel = m_callNotifDialog->buttonSelection();
    bool wasAccept = (m_callNotifAcceptBtn && sel == m_callNotifAcceptBtn);
    bool wasDecline = (m_callNotifDeclineBtn && sel == m_callNotifDeclineBtn);
    bool wasInCallDlg = m_inLockCallDialog;
    dismissIncomingCallDialog();

    if (result == bb::platform::NotificationResult::Error) {
        qWarning() << "[Call] UI NotificationDialog error";
        return;
    }
    if (wasInCallDlg) {
        if (wasDecline) {
            hangupCall();
        }
        return;
    }
    if (wasDecline && m_callState == "ringing") {
        hangupCall();
        return;
    }
    if (wasAccept && m_callState == "ringing") {
        acceptCall();
        if (!m_appFullscreen || m_appAsleep) {
            showActiveLockCallDialog(m_callCallerName);
        }
    }
}

