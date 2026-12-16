#include "backend.h"

#include <bb/AbstractBpsEventHandler>
#include <bb/system/CardDoneMessage>
#include <bb/system/InvokeManager>
#include <bb/system/InvokeRequest>
#include <bps/geolocation.h>
#include <QDateTime>
#include <QDebug>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QNetworkReply>
#include <QTimer>

void Backend::startVoiceRecord()
{
    if (m_activeThreadId.isEmpty() || !m_connected || m_voiceRecording) {
        return;
    }
    if (!m_callState.isEmpty()) {
        emit toast(trKey("toastFinishCallFirst"));
        return;
    }
    m_voiceFilePath = QDir::tempPath() + "/m10_voice_" + QString::number(QDateTime::currentMSecsSinceEpoch()) + ".ogg";
    m_voiceSeconds = 0;
    m_voiceRecording = true;
    m_voiceRecorder->startRecording(m_voiceFilePath);
    m_voiceTimer->start();
    emit voiceChanged();
}

void Backend::stopAndSendVoice()
{
    if (!m_voiceRecording) {
        return;
    }
    m_voiceRecording = false;
    m_voiceTimer->stop();
    m_voiceRecorder->stopRecording();
    emit voiceChanged();

    const QString recErr = m_voiceRecorder->lastError();
    const int durMs = m_voiceRecorder->durationMs();
    const QString path = m_voiceFilePath;
    m_voiceFilePath.clear();

    if (!recErr.isEmpty()) {
        if (!path.isEmpty()) {
            QFile::remove(path);
        }
        emit toast(recErr);
        return;
    }
    QFileInfo fi(path);
    if (durMs < 300 || !fi.exists() || fi.size() <= 0) {
        if (!path.isEmpty()) {
            QFile::remove(path);
        }
        emit toast(trKey("toastVoiceTooShort"));
        return;
    }
    if (m_activeThreadId.isEmpty()) {
        QFile::remove(path);
        return;
    }

    m_voiceLastSentPath = path;
    setBusy(true);
    m_chatError.clear();
    emit activeThreadChanged();
    QVariantMap body;
    body.insert("path", path);
    body.insert("is_voice", true);
    body.insert("duration_ms", durMs);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/send-media", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onSendMediaFinished()));
}

void Backend::cancelVoiceRecord()
{
    if (!m_voiceRecording && m_voiceFilePath.isEmpty()) {
        return;
    }
    m_voiceRecording = false;
    m_voiceTimer->stop();
    if (m_voiceRecorder) {
        m_voiceRecorder->stopRecording();
    }
    if (!m_voiceFilePath.isEmpty()) {
        QFile::remove(m_voiceFilePath);
        m_voiceFilePath.clear();
    }
    m_voiceSeconds = 0;
    emit voiceChanged();
}

void Backend::onVoiceTick()
{
    if (m_voiceRecording) {
        ++m_voiceSeconds;
        emit voiceChanged();
    }
}

class BpsGeoLocator : public QObject, public bb::AbstractBpsEventHandler
{
public:
    explicit BpsGeoLocator(Backend *owner)
        : QObject(owner), m_owner(owner), m_active(false) {}

    virtual ~BpsGeoLocator() {
        stop();
    }

    bool start() {
        if (m_active) {
            return true;
        }
        geolocation_set_period(1);
        geolocation_set_last_known(true);
        if (geolocation_request_events(0) != BPS_SUCCESS) {
            return false;
        }
        subscribe(geolocation_get_domain());
        m_active = true;
        return true;
    }

    void stop() {
        if (!m_active) {
            return;
        }
        unsubscribe(geolocation_get_domain());
        geolocation_stop_events(0);
        m_active = false;
    }

    virtual void event(bps_event_t *event) {
        if (!m_active || !event || !m_owner) {
            return;
        }
        if (bps_event_get_domain(event) != geolocation_get_domain()) {
            return;
        }
        const int code = bps_event_get_code(event);
        if (code == GEOLOCATION_INFO) {
            if (geolocation_event_is_latitude_valid(event) && geolocation_event_is_longitude_valid(event)) {
                const double lat = geolocation_event_get_latitude(event);
                const double lon = geolocation_event_get_longitude(event);
                stop();
                m_owner->onGeoFix(lat, lon);
            }
        } else if (code == GEOLOCATION_ERROR) {
            stop();
            m_owner->onGeoError("Location service error");
        }
    }

private:
    Backend *m_owner;
    bool m_active;
};

void Backend::captureCameraPhoto()
{
    if (!m_connected || m_activeThreadId.isEmpty()) {
        return;
    }
    bb::system::InvokeRequest req;
    req.setTarget("sys.camera.card");
    req.setAction("bb.action.CAPTURE");
    req.setData("photo");
    m_waitingCameraPhoto = true;
    m_invoke->invoke(req);
}

void Backend::onChildCardDone(const bb::system::CardDoneMessage &message)
{
    if (!m_waitingCameraPhoto) {
        return;
    }
    QString path = message.data();
    if (path.startsWith("file://")) {
        path = path.mid(7);
    }
    const QString lower = path.toLower();
    const bool isImage = lower.endsWith(".jpg") || lower.endsWith(".jpeg") || lower.endsWith(".png");
    if (path.isEmpty() || !isImage || !QFile::exists(path)) {
        if (message.reason() != "save") {
            m_waitingCameraPhoto = false;
        }
        return;
    }
    m_waitingCameraPhoto = false;
    sendMedia(path);
}

void Backend::sendCurrentLocation()
{
    if (!m_connected || m_activeThreadId.isEmpty()) {
        return;
    }
    if (!m_geoLocator) {
        m_geoLocator = new BpsGeoLocator(this);
    }
    if (!m_geoTimeout) {
        m_geoTimeout = new QTimer(this);
        m_geoTimeout->setSingleShot(true);
        connect(m_geoTimeout, SIGNAL(timeout()), this, SLOT(onGeoTimeout()));
    }
    if (!m_geoLocator->start()) {
        emit toast(trKey("toastLocationUnavailable"));
        return;
    }
    emit toast(trKey("toastGettingLocation"));
    m_geoTimeout->start(12000);
}

void Backend::onGeoFix(double lat, double lon)
{
    if (m_geoTimeout) {
        m_geoTimeout->stop();
    }
    const QString url = QString::fromLatin1("https://maps.google.com/?q=%1,%2")
                            .arg(lat, 0, 'f', 6)
                            .arg(lon, 0, 'f', 6);
    sendMessage(url);
}

void Backend::onGeoError(const QString &err)
{
    if (m_geoTimeout) {
        m_geoTimeout->stop();
    }
    emit toast(err);
}

void Backend::onGeoTimeout()
{
    if (m_geoLocator) {
        m_geoLocator->stop();
    }
    emit toast(trKey("toastGpsTimeout"));
}

