#include "backend.h"

#include <bb/AbstractBpsEventHandler>
#include <bb/system/CardDoneMessage>
#include <bb/system/InvokeManager>
#include <bb/system/InvokeRequest>
#include <bb/system/InvokeTargetReply>
#include <bps/geolocation.h>
#include <QAtomicInt>
#include <QDateTime>
#include <QDebug>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QNetworkReply>
#include <QPointer>
#include <QThread>
#include <QTimer>
#include <QUrl>
#include <opus/opus.h>

void Backend::startVoiceRecord()
{
    if (m_activeThreadId.isEmpty() || !m_connected || m_voiceRecording) {
        return;
    }
    if (!m_callState.isEmpty()) {
        emit toast(trKey("toastFinishCallFirst"));
        return;
    }
    if (m_voicePreviewReady && !m_voiceFilePath.isEmpty()) {
        QFile::remove(m_voiceFilePath);
        m_voiceFilePath.clear();
        m_voicePreviewReady = false;
        m_voicePreviewDurationMs = 0;
    }
    m_voiceFilePath = QDir::tempPath() + "/m10_voice_" + QString::number(QDateTime::currentMSecsSinceEpoch()) + ".ogg";
    m_voiceSeconds = 0;
    m_voiceRecording = true;
    m_voiceRecorder->startRecording(m_voiceFilePath);
    m_voiceTimer->start();
    emit voiceChanged();
}

void Backend::uploadVoiceFile(const QString &path, int durMs)
{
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

    queueMedia(QStringList() << path, QString(), false, durMs);
}

void Backend::stopVoiceForPreview()
{
    if (!m_voiceRecording) {
        return;
    }
    m_voiceRecording = false;
    m_voiceTimer->stop();
    m_voiceRecorder->stopRecording();

    const QString recErr = m_voiceRecorder->lastError();
    const int durMs = m_voiceRecorder->durationMs();
    QFileInfo fi(m_voiceFilePath);
    if (!recErr.isEmpty() || durMs < 300 || !fi.exists() || fi.size() <= 0) {
        if (!m_voiceFilePath.isEmpty()) {
            QFile::remove(m_voiceFilePath);
            m_voiceFilePath.clear();
        }
        m_voicePreviewReady = false;
        m_voicePreviewDurationMs = 0;
        emit voiceChanged();
        emit toast(recErr.isEmpty() ? trKey("toastVoiceTooShort") : recErr);
        return;
    }
    m_voicePreviewReady = true;
    m_voicePreviewDurationMs = durMs;
    emit voiceChanged();
}

void Backend::sendRecordedVoice()
{
    if (!m_voicePreviewReady || m_voiceFilePath.isEmpty()) {
        return;
    }
    const QString path = m_voiceFilePath;
    const int durMs = m_voicePreviewDurationMs;
    m_voiceFilePath.clear();
    m_voicePreviewReady = false;
    m_voicePreviewDurationMs = 0;
    m_voiceSeconds = 0;
    emit voiceChanged();
    uploadVoiceFile(path, durMs);
}

void Backend::stopAndSendVoice()
{
    if (!m_voiceRecording) {
        return;
    }
    m_voiceRecording = false;
    m_voicePreviewReady = false;
    m_voicePreviewDurationMs = 0;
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
    uploadVoiceFile(path, durMs);
}

void Backend::cancelVoiceRecord()
{
    if (!m_voiceRecording && !m_voicePreviewReady && m_voiceFilePath.isEmpty()) {
        return;
    }
    m_voiceRecording = false;
    m_voicePreviewReady = false;
    m_voicePreviewDurationMs = 0;
    m_voiceTimer->stop();
    if (m_voiceRecorder) {
        m_voiceRecorder->stopRecording();
    }
    if (!m_voiceFilePath.isEmpty()) {
        QFile::remove(m_voiceFilePath + ".pcm.wav");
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
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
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

void Backend::startLiveLocation(int durationMinutes)
{
    if (!m_connected || m_activeThreadId.isEmpty() || durationMinutes <= 0) {
        return;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    m_liveLocationActive = true;
    m_liveLocationThreadId = m_activeThreadId;
    m_liveLocationEndMs = nowMs + static_cast<qint64>(durationMinutes) * 60000;
    m_liveLocationLastFixMs = 0;
    m_liveLocationTimer->start();
    emit liveLocationChanged();
    sendCurrentLocation();
}

void Backend::stopLiveLocation()
{
    if (!m_liveLocationActive) {
        return;
    }
    m_liveLocationActive = false;
    m_liveLocationThreadId.clear();
    m_liveLocationEndMs = 0;
    m_liveLocationLastFixMs = 0;
    m_liveLocationTimer->stop();
    if (m_geoLocator) {
        m_geoLocator->stop();
    }
    emit liveLocationChanged();
}

void Backend::onLiveLocationTick()
{
    if (!m_liveLocationActive) {
        m_liveLocationTimer->stop();
        return;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    if (nowMs >= m_liveLocationEndMs || !m_connected || m_liveLocationThreadId.isEmpty()) {
        stopLiveLocation();
        return;
    }
    emit liveLocationChanged();
    if (nowMs - m_liveLocationLastFixMs >= 120000) {
        m_liveLocationLastFixMs = nowMs;
        if (m_geoLocator && m_geoTimeout && m_geoLocator->start()) {
            m_geoTimeout->start(12000);
        }
    }
}

void Backend::onGeoFix(double lat, double lon)
{
    if (m_geoTimeout) {
        m_geoTimeout->stop();
    }
    const QString url = QString::fromLatin1("https://maps.google.com/?q=%1,%2")
                            .arg(lat, 0, 'f', 6)
                            .arg(lon, 0, 'f', 6);
    if (m_liveLocationActive && !m_liveLocationThreadId.isEmpty()) {
        m_liveLocationLastFixMs = QDateTime::currentMSecsSinceEpoch();
        const QString msg = liveLocationRemainingText() + QString(" — ") + url;
        if (m_liveLocationThreadId == m_activeThreadId) {
            sendMessage(msg);
        } else {
            QVariantMap body;
            body.insert("text", msg);
            QNetworkReply *reply = postJson("/threads/" + m_liveLocationThreadId + "/send", body);
            connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        }
        return;
    }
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

namespace {

inline quint16 readLe16(const unsigned char *p)
{
    return static_cast<quint16>(p[0]) | (static_cast<quint16>(p[1]) << 8);
}

inline void writeLe16(unsigned char *p, quint16 v)
{
    p[0] = static_cast<unsigned char>(v & 0xFF);
    p[1] = static_cast<unsigned char>((v >> 8) & 0xFF);
}

inline void writeLe32(unsigned char *p, quint32 v)
{
    p[0] = static_cast<unsigned char>(v & 0xFF);
    p[1] = static_cast<unsigned char>((v >> 8) & 0xFF);
    p[2] = static_cast<unsigned char>((v >> 16) & 0xFF);
    p[3] = static_cast<unsigned char>((v >> 24) & 0xFF);
}

bool decodeOggOpusToWav(const QString &srcPath, const QString &wavPath)
{
    QFile inFile(srcPath);
    if (!inFile.open(QIODevice::ReadOnly)) {
        return false;
    }
    const qint64 fileSize = inFile.size();
    if (fileSize < 28 || fileSize > (25LL << 20)) {
        return false;
    }
    const QByteArray raw = inFile.readAll();
    inFile.close();
    const unsigned char *buf = reinterpret_cast<const unsigned char *>(raw.constData());
    const int total = raw.size();
    if (total < 28 || raw.left(4) != "OggS") {
        return false;
    }

    int channels = 1;
    int skipRemaining = 0;
    bool seenHead = false;
    bool seenTags = false;
    OpusDecoder *dec = 0;
    quint32 totalPcmBytes = 0;
    QByteArray packet;

    static QAtomicInt s_tmpSeq(0);
    const QString tmpPath = wavPath + ".tmp." + QString::number(s_tmpSeq.fetchAndAddRelaxed(1));
    QFile outFile(tmpPath);
    bool outOpen = false;
    unsigned char hdr[44];
    std::memset(hdr, 0, sizeof(hdr));

    int pos = 0;
    while (pos + 27 <= total) {
        if (buf[pos] != 'O' || buf[pos + 1] != 'g' || buf[pos + 2] != 'g' || buf[pos + 3] != 'S') {
            break;
        }
        const int numSegs = buf[pos + 26];
        const int tablePos = pos + 27;
        const int bodyStart = tablePos + numSegs;
        if (bodyStart > total) {
            break;
        }
        int dataPos = bodyStart;
        for (int s = 0; s < numSegs; ++s) {
            const int segLen = buf[tablePos + s];
            if (dataPos + segLen > total) {
                dataPos = total;
                break;
            }
            if (segLen > 0) {
                packet.append(reinterpret_cast<const char *>(buf + dataPos), segLen);
            }
            dataPos += segLen;
            if (segLen < 255) {
                if (!seenHead) {
                    if (packet.size() >= 19 && packet.left(8) == "OpusHead") {
                        const unsigned char *hp = reinterpret_cast<const unsigned char *>(packet.constData());
                        channels = (hp[9] == 2) ? 2 : 1;
                        skipRemaining = static_cast<int>(readLe16(hp + 10));
                        int err = 0;
                        dec = opus_decoder_create(48000, channels, &err);
                        if (err != OPUS_OK || !dec) {
                            if (dec) {
                                opus_decoder_destroy(dec);
                            }
                            return false;
                        }
                        if (!outFile.open(QIODevice::WriteOnly | QIODevice::Truncate) ||
                            outFile.write(reinterpret_cast<const char *>(hdr), 44) != 44) {
                            opus_decoder_destroy(dec);
                            outFile.close();
                            QFile::remove(tmpPath);
                            return false;
                        }
                        outOpen = true;
                        seenHead = true;
                    } else {
                        return false;
                    }
                } else if (!seenTags && packet.startsWith("OpusTags")) {
                    seenTags = true;
                } else if (dec && outOpen && !packet.isEmpty()) {
                    seenTags = true;
                    opus_int16 pcmFrame[5760 * 2];
                    const int decoded = opus_decode(
                        dec,
                        reinterpret_cast<const unsigned char *>(packet.constData()),
                        packet.size(),
                        pcmFrame,
                        5760,
                        0);
                    if (decoded > 0) {
                        int startSample = 0;
                        if (skipRemaining > 0) {
                            const int toSkip = qMin(decoded, skipRemaining);
                            skipRemaining -= toSkip;
                            startSample = toSkip;
                        }
                        if (startSample < decoded) {
                            const int writeBytes = (decoded - startSample) * channels * static_cast<int>(sizeof(opus_int16));
                            const qint64 w = outFile.write(
                                reinterpret_cast<const char *>(pcmFrame + startSample * channels),
                                writeBytes);
                            if (w != writeBytes) {
                                opus_decoder_destroy(dec);
                                outFile.close();
                                QFile::remove(tmpPath);
                                return false;
                            }
                            totalPcmBytes += static_cast<quint32>(writeBytes);
                        }
                    }
                }
                packet.clear();
            }
        }
        pos = dataPos;
    }

    if (dec) {
        opus_decoder_destroy(dec);
        dec = 0;
    }
    if (!seenHead || !outOpen || totalPcmBytes == 0) {
        if (outOpen) {
            outFile.close();
            QFile::remove(tmpPath);
        }
        return false;
    }

    std::memcpy(hdr + 0, "RIFF", 4);
    writeLe32(hdr + 4, static_cast<quint32>(36 + totalPcmBytes));
    std::memcpy(hdr + 8, "WAVE", 4);
    std::memcpy(hdr + 12, "fmt ", 4);
    writeLe32(hdr + 16, 16);
    writeLe16(hdr + 20, 1);
    writeLe16(hdr + 22, static_cast<quint16>(channels));
    writeLe32(hdr + 24, 48000);
    writeLe32(hdr + 28, static_cast<quint32>(48000 * channels * 2));
    writeLe16(hdr + 32, static_cast<quint16>(channels * 2));
    writeLe16(hdr + 34, 16);
    std::memcpy(hdr + 36, "data", 4);
    writeLe32(hdr + 40, totalPcmBytes);

    if (!outFile.seek(0) || outFile.write(reinterpret_cast<const char *>(hdr), 44) != 44) {
        outFile.close();
        QFile::remove(tmpPath);
        return false;
    }
    outFile.flush();
    outFile.close();
    QFile::remove(wavPath);
    if (!QFile::rename(tmpPath, wavPath)) {
        QFile::remove(tmpPath);
        return false;
    }
    return true;
}

class AudioDecodeWorker : public QThread
{
public:
    AudioDecodeWorker(QObject *owner, const QString &rawPath, const QString &title, const QString &srcPath, const QString &wavPath)
        : QThread(0)
        , m_owner(owner)
        , m_rawPath(rawPath)
        , m_title(title)
        , m_srcPath(srcPath)
        , m_wavPath(wavPath)
    {
    }

protected:
    virtual void run()
    {
        const bool ok = decodeOggOpusToWav(m_srcPath, m_wavPath);
        const QString uri = QUrl::fromLocalFile(ok ? m_wavPath : m_srcPath).toString();
        QObject *owner = m_owner.data();
        if (owner) {
            QMetaObject::invokeMethod(
                owner,
                "onAudioDecoded",
                Qt::QueuedConnection,
                Q_ARG(QString, m_rawPath),
                Q_ARG(QString, m_title),
                Q_ARG(QString, uri));
        }
    }

private:
    QPointer<QObject> m_owner;
    QString m_rawPath;
    QString m_title;
    QString m_srcPath;
    QString m_wavPath;
};

} // namespace

void Backend::onAudioDecoded(const QString &rawPath, const QString &title, const QString &playableUri)
{
    emit audioPrepared(rawPath, title, playableUri);
}

void Backend::preparePlayableAudioAsync(const QString &filePath, const QString &title)
{
    QString clean = filePath.trimmed();
    if (clean.startsWith("file://")) {
        clean = clean.mid(7);
    }
    if (clean.isEmpty()) {
        return;
    }
    QFileInfo fi(clean);
    if (!fi.exists() || fi.size() <= 0) {
        return;
    }
    QFile f(clean);
    if (f.open(QIODevice::ReadOnly)) {
        const QByteArray head = f.read(128);
        f.close();
        if (head.startsWith("OggS") && head.contains("OpusHead")) {
            const QString wavPath = clean + ".pcm.wav";
            QFileInfo wfi(wavPath);
            if (wfi.exists() && wfi.size() > 44) {
                emit audioPrepared(filePath.trimmed(), title, QUrl::fromLocalFile(wavPath).toString());
                return;
            }
            AudioDecodeWorker *worker = new AudioDecodeWorker(this, filePath.trimmed(), title, clean, wavPath);
            connect(worker, SIGNAL(finished()), worker, SLOT(deleteLater()));
            worker->start();
            return;
        }
    }
    emit audioPrepared(filePath.trimmed(), title, QUrl::fromLocalFile(clean).toString());
}

QString Backend::preparePlayableAudioUri(const QString &filePath)
{
    QString clean = filePath.trimmed();
    if (clean.startsWith("file://")) {
        clean = clean.mid(7);
    }
    if (clean.isEmpty()) {
        return QString();
    }
    QFileInfo fi(clean);
    if (!fi.exists() || fi.size() <= 0) {
        return QString();
    }
    QFile f(clean);
    if (f.open(QIODevice::ReadOnly)) {
        const QByteArray head = f.read(128);
        f.close();
        if (head.startsWith("OggS") && head.contains("OpusHead")) {
            const QString wavPath = clean + ".pcm.wav";
            QFileInfo wfi(wavPath);
            if (wfi.exists() && wfi.size() > 44) {
                return QUrl::fromLocalFile(wavPath).toString();
            }
            if (decodeOggOpusToWav(clean, wavPath)) {
                return QUrl::fromLocalFile(wavPath).toString();
            }
        }
    }
    return QUrl::fromLocalFile(clean).toString();
}

