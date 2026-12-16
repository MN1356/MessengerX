#include "backend.h"

#include <bb/ImageData>
#include <bb/PixelFormat>
#include <bb/platform/Notification>
#include <bb/platform/NotificationDialog>
#include <bb/platform/NotificationType>
#include <bb/system/InvokeRequest>
#include <bb/system/SystemUiButton>
#include <QDebug>
#include <QNetworkReply>
#include <QTimer>

#include <cstring>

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
        emit callChanged();
        emit toast(trKey("toastCallFailed"));
        return;
    }

    QVariantMap m = v.toMap();
    QString st = m.value("state").toString();
    if (!st.isEmpty() && m_callState == "calling") {
        m_callState = st;
        emit callChanged();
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
    emit callChanged();
    QNetworkReply *reply = postJson("/call/hangup", QVariantMap());
    connect(reply, SIGNAL(finished()), this, SLOT(onHangupCallFinished()));
}

void Backend::setCallMinimized(bool minimized)
{
    if (m_callMinimized != minimized) {
        m_callMinimized = minimized;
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

    m_callNotifAcceptBtn = new bb::system::SystemUiButton("Answer");
    m_callNotifDeclineBtn = new bb::system::SystemUiButton("Decline");

    bb::system::InvokeRequest acceptReq;
    acceptReq.setTarget("com.NhatLee.MessengerX");
    acceptReq.setAction("bb.action.OPEN");
    acceptReq.setMimeType("text/plain");
    acceptReq.setData(QByteArray("call_accept"));

    m_callNotifDialog->appendButton(m_callNotifAcceptBtn, acceptReq);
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
    dismissIncomingCallDialog();

    if (result == bb::platform::NotificationResult::Error) {
        qWarning() << "[Call] UI NotificationDialog error";
        return;
    }
    if (wasDecline && m_callState == "ringing") {
        hangupCall();
        return;
    }
    if (wasAccept && m_callState == "ringing") {
        acceptCall();
    }
}

