#include "backend.h"

#include <bb/AbstractBpsEventHandler>
#include <bb/cascades/Application>
#include <bb/cascades/Window>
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
#include <bb/system/SystemListDialog>
#include <bb/system/SystemUiButton>
#include <bps/bps.h>
#include <bps/screen_input_guard.h>
#include <bps/sensor.h>
#include <errno.h>
#include <QDateTime>
#include <QDebug>
#include <QFile>
#include <QNetworkReply>
#include <QTimer>
#include <QUrl>

#include <cstring>

static void setCallKeepAwake(bool on)
{
    bb::cascades::Application *app = bb::cascades::Application::instance();
    if (app && app->mainWindow()) {
        app->mainWindow()->setScreenIdleMode(on ? bb::cascades::ScreenIdleMode::KeepAwake
                                                : bb::cascades::ScreenIdleMode::Normal);
    }
}

class BpsProximityMonitor : public QObject, public bb::AbstractBpsEventHandler
{
public:
    explicit BpsProximityMonitor(Backend *owner)
        : QObject(owner), m_owner(owner), m_active(false),
          m_sensorNear(false), m_guardNear(false), m_lastNear(false) {}

    virtual ~BpsProximityMonitor() {
        stop();
    }

    bool start() {
        if (m_active) {
            return true;
        }
        setCallKeepAwake(true);
        subscribe(sensor_get_domain());
        if (sensor_request_events(SENSOR_TYPE_PROXIMITY) != BPS_SUCCESS) {
            qWarning() << "[CallProximity] sensor_request_events failed errno=" << errno;
        }
        if (sensor_set_background(SENSOR_TYPE_PROXIMITY, true) != BPS_SUCCESS) {
            qWarning() << "[CallProximity] sensor_set_background failed errno=" << errno;
        }
        subscribe(screen_input_guard_get_domain());
        if (screen_input_guard_request_events(0) != BPS_SUCCESS ||
            screen_input_guard_enable() != BPS_SUCCESS) {
            qWarning() << "[CallProximity] screen_input_guard enable failed errno=" << errno;
        }
        m_sensorNear = false;
        m_guardNear = false;
        m_lastNear = false;
        m_active = true;
        qDebug() << "[CallProximity] started (sensor + screen_input_guard)";
        return true;
    }

    void stop() {
        if (!m_active) {
            return;
        }
        screen_input_guard_disable();
        screen_input_guard_stop_events(0);
        unsubscribe(screen_input_guard_get_domain());
        sensor_stop_events(SENSOR_TYPE_PROXIMITY);
        unsubscribe(sensor_get_domain());
        setCallKeepAwake(false);
        m_sensorNear = false;
        m_guardNear = false;
        m_lastNear = false;
        m_active = false;
        qDebug() << "[CallProximity] stopped";
    }

    virtual void event(bps_event_t *event) {
        if (!m_active || !event || !m_owner) {
            return;
        }
        if (bps_event_get_domain(event) == screen_input_guard_get_domain()) {
            if (bps_event_get_code(event) == SCREEN_INPUT_GUARD_EVENT_STATUS) {
                const bool guardNear = (screen_input_guard_event_get_status(event) == SCREEN_INPUT_GUARD_STATUS_ACTIVATED);
                if (guardNear != m_guardNear) {
                    m_guardNear = guardNear;
                    qDebug() << "[CallProximity] screen_input_guard near=" << m_guardNear;
                }
                const bool combined = m_sensorNear || m_guardNear;
                m_lastNear = combined;
                m_owner->onProximityChanged(combined);
            }
            return;
        }
        if (bps_event_get_domain(event) != sensor_get_domain() ||
            bps_event_get_code(event) != SENSOR_PROXIMITY_READING) {
            return;
        }
        // HyperBerry / BB10 BPS: 0.0 is close, >= 1.0 (e.g. 25.5 on Passport) is far.
        const float reading = sensor_event_get_proximity(event);
        const bool close = (reading == reading) && (reading < 0.5f);
        if (close != m_sensorNear) {
            m_sensorNear = close;
            qDebug() << "[CallProximity] sensor reading=" << reading << "close=" << close;
        }
        const bool combined = m_sensorNear || m_guardNear;
        m_lastNear = combined;
        m_owner->onProximityChanged(combined);
    }

private:
    Backend *m_owner;
    bool m_active;
    bool m_sensorNear;
    bool m_guardNear;
    bool m_lastNear;
};

void Backend::updateCallProximity()
{
    const bool need = !m_shuttingDown && m_appFullscreen && m_callSheetOpen &&
                      !m_callMinimized && callAudioRoute() == "handset" && m_callType != "video" &&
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
                       !m_callMinimized && callAudioRoute() == "handset" && m_callType != "video" &&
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
        emit callChanged();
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
    m_callAudioRoute = CallAudioPlayer::RouteAuto;
    m_lastCallAudioRoute = callAudioRoute();
    m_callMinimized = false;
    m_callSeconds = 0;
    m_callDurationTimer->stop();
    m_callAudio->setMuted(false);
    m_callAudio->setAudioRoute(CallAudioPlayer::RouteAuto);
    QFile::remove(QDir::homePath() + "/lockcall_speaker.txt");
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
    m_callAudioRoute = CallAudioPlayer::RouteAuto;
    m_lastCallAudioRoute = callAudioRoute();
    m_callMinimized = false;
    m_callSeconds = 0;
    m_callDurationTimer->stop();
    m_callAudio->setMuted(false);
    m_callAudio->setAudioRoute(CallAudioPlayer::RouteAuto);
    QFile::remove(QDir::homePath() + "/lockcall_speaker.txt");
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
    m_callAudioRoute = CallAudioPlayer::RouteAuto;
    m_lastCallAudioRoute.clear();
    m_callMinimized = false;
    m_callAudio->setMuted(false);
    m_callAudio->setAudioRoute(CallAudioPlayer::RouteAuto);
    QFile::remove(QDir::homePath() + "/lockcall_speaker.txt");
    QFile::remove(QDir::homePath() + "/lockcall_open_video.txt");
    m_pendingCallVideo = false;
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
    } else if (!minimized && !m_callSheetOpen && callActive()) {
        emit callChanged();
    }
}

void Backend::onCallTick()
{
    if (m_callState == "connected") {
        ++m_callSeconds;
        if (m_callAudio && m_callAudio->isCallAudioRunning()) {
            const QString sfPath = QDir::homePath() + "/lockcall_speaker.txt";
            QFile sf(sfPath);
            if (sf.exists() && sf.open(QIODevice::ReadOnly)) {
                const bool wantSpk = (QString::fromUtf8(sf.readAll()).trimmed() == "1");
                sf.close();
                QFile::remove(sfPath);
                if (wantSpk != m_callSpeaker) {
                    setCallAudioRoute(wantSpk ? QLatin1String("speaker") : QLatin1String("auto"));
                }
            }
        }
        if (m_appFullscreen) {
            const QString vfPath = QDir::homePath() + "/lockcall_open_video.txt";
            if (QFile::exists(vfPath)) {
                QFile::remove(vfPath);
                setCallMinimized(false);
                if (m_callType != "video") {
                    upgradeToVideoCall();
                } else if (!m_callCameraEnabled) {
                    toggleCamera();
                }
            }
        }
        const QString curRoute = callAudioRoute();
        if (curRoute != m_lastCallAudioRoute) {
            m_lastCallAudioRoute = curRoute;
            m_callSpeaker = (curRoute == QLatin1String("speaker"));
            updateCallProximity();
        }
        emit callChanged();
    }
}

void Backend::stopCallMedia()
{
    if (m_audioRouteDialog) {
        m_audioRouteDialog->disconnect(this);
        m_audioRouteDialog->cancel();
        m_audioRouteDialog->deleteLater();
        m_audioRouteDialog = 0;
    }
    m_audioRouteChoices.clear();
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

void Backend::setCallAudioRoute(const QString &route)
{
    const QString r = route.trimmed().toLower();
    int target = CallAudioPlayer::RouteAuto;
    if (r == QLatin1String("bluetooth")) {
        target = CallAudioPlayer::RouteBluetooth;
    } else if (r == QLatin1String("headset")) {
        target = CallAudioPlayer::RouteHeadset;
    } else if (r == QLatin1String("speaker")) {
        target = CallAudioPlayer::RouteSpeaker;
    } else if (r == QLatin1String("handset")) {
        target = CallAudioPlayer::RouteHandset;
    }
    m_callAudioRoute = target;
    m_callAudio->setAudioRoute(m_callAudioRoute);
    const QString eff = callAudioRoute();
    m_lastCallAudioRoute = eff;
    m_callSpeaker = (eff == QLatin1String("speaker"));
    updateCallProximity();
    emit callChanged();
}

void Backend::toggleSpeaker()
{
    QFile::remove(QDir::homePath() + "/lockcall_speaker.txt");
    const QStringList routes = CallAudioPlayer::availableRoutes();
    const QString activeRoute = callAudioRoute();
    if (routes.size() <= 2) {
        setCallAudioRoute(activeRoute == QLatin1String("speaker") ? QLatin1String("handset") : QLatin1String("speaker"));
        return;
    }
    if (m_audioRouteDialog) {
        m_audioRouteDialog->disconnect(this);
        m_audioRouteDialog->cancel();
        m_audioRouteDialog->deleteLater();
        m_audioRouteDialog = 0;
    }
    m_audioRouteChoices = routes;
    bb::system::SystemListDialog *dlg = new bb::system::SystemListDialog(this);
    dlg->setTitle(trKey("audioOutput"));
    dlg->confirmButton()->setLabel(trKey("ok"));
    dlg->cancelButton()->setLabel(trKey("cancel"));
    for (int i = 0; i < routes.size(); ++i) {
        const QString r = routes.at(i);
        QString label = trKey("earpiece");
        if (r == QLatin1String("bluetooth")) {
            label = trKey("bluetoothAudio");
        } else if (r == QLatin1String("headset")) {
            label = trKey("wiredHeadset");
        } else if (r == QLatin1String("speaker")) {
            label = trKey("speakerOn");
        }
        dlg->appendItem(label, true, r == activeRoute);
    }
    connect(dlg, SIGNAL(finished(bb::system::SystemUiResult::Type)),
            this, SLOT(onAudioRouteDialogFinished(bb::system::SystemUiResult::Type)));
    m_audioRouteDialog = dlg;
    dlg->show();
}

void Backend::onAudioRouteDialogFinished(bb::system::SystemUiResult::Type result)
{
    if (!sender() || sender() != m_audioRouteDialog) {
        return;
    }
    bb::system::SystemListDialog *dlg = m_audioRouteDialog;
    m_audioRouteDialog = 0;
    if (dlg) {
        if (result == bb::system::SystemUiResult::ConfirmButtonSelection) {
            const QList<int> sel = dlg->selectedIndices();
            if (!sel.isEmpty()) {
                const int idx = sel.first();
                if (idx >= 0 && idx < m_audioRouteChoices.size()) {
                    setCallAudioRoute(m_audioRouteChoices.at(idx));
                }
            }
        }
        dlg->deleteLater();
    }
    m_audioRouteChoices.clear();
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
    m_callNotifDialog->setTitle((callType == "video"
        ? trKey("incomingVideoCall")
        : trKey("incomingVoiceCall")) + QString(" \u2014 MessengerX"));
    m_callNotifDialog->setBody(callerName.trimmed().isEmpty() ? trKey("messengerCall") : callerName.trimmed());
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

    m_callNotifAcceptBtn = new bb::system::SystemUiButton(trKey("answer"));
    m_callNotifDeclineBtn = new bb::system::SystemUiButton(trKey("decline"));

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

    const QString callTitle = callType == "video" ? trKey("incomingVideoCall") : trKey("incomingVoiceCall");
    const QString callBody = callerName.trimmed().isEmpty() ? trKey("messengerCall") : callerName.trimmed();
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
    m_callNotifDialog->setTitle(trKey("inCallTitle"));
    m_callNotifDialog->setBody(callerName.trimmed().isEmpty() ? trKey("messengerCall") : callerName.trimmed());
    m_callNotifDialog->setRepeat(false);

    m_callNotifAcceptBtn = 0;
    m_callNotifDeclineBtn = new bb::system::SystemUiButton(trKey("decline"));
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

