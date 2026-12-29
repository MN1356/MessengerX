#include "voice_recorder.h"

#include <QByteArray>
#include <QDateTime>
#include <QDebug>
#include <QFile>
#include <QMutexLocker>
#include <QVector>

#include <audio/audio_manager_device.h>
#include <audio/audio_manager_routing.h>
#include <errno.h>
#include <opus/opus.h>
#include <stdint.h>
#include <sys/asoundlib.h>
#include <unistd.h>

#include <cstring>

namespace {

const int kOpusRate = 16000;
const int kCaptureNativeRate = 48000;
const int kFrameSamples = 320; // 20 ms at 16 kHz (960 samples at 48 kHz)
const int kFrameBytes = kFrameSamples * static_cast<int>(sizeof(opus_int16));
const int kDecimTaps = 31;
const int kMaxDurationFrames = 15000; // 300s (5 minutes)

const float kDecimFir31[kDecimTaps] = {
    -0.00000000f,  0.00005359f, -0.00012679f, -0.00101443f, -0.00180425f,  0.00000000f,
     0.00574443f,  0.01095402f,  0.00553639f, -0.01589604f, -0.04010544f, -0.03490185f,
     0.02784319f,  0.14081001f,  0.25291318f,  0.29998796f,  0.25291318f,  0.14081001f,
     0.02784319f, -0.03490185f, -0.04010544f, -0.01589604f,  0.00553639f,  0.01095402f,
     0.00574443f,  0.00000000f, -0.00180425f, -0.00101443f, -0.00012679f,  0.00005359f,
    -0.00000000f
};

void appendLe16(QByteArray *buf, quint16 v)
{
    buf->append(static_cast<char>(v & 0xFF));
    buf->append(static_cast<char>((v >> 8) & 0xFF));
}

void appendLe32(QByteArray *buf, quint32 v)
{
    buf->append(static_cast<char>(v & 0xFF));
    buf->append(static_cast<char>((v >> 8) & 0xFF));
    buf->append(static_cast<char>((v >> 16) & 0xFF));
    buf->append(static_cast<char>((v >> 24) & 0xFF));
}

void appendLe64(QByteArray *buf, quint64 v)
{
    appendLe32(buf, static_cast<quint32>(v & 0xFFFFFFFFULL));
    appendLe32(buf, static_cast<quint32>((v >> 32) & 0xFFFFFFFFULL));
}

quint32 oggCrc32(const unsigned char *data, int len)
{
    quint32 crc = 0;
    for (int i = 0; i < len; ++i) {
        crc ^= static_cast<quint32>(data[i]) << 24;
        for (int b = 0; b < 8; ++b) {
            if (crc & 0x80000000U) {
                crc = (crc << 1) ^ 0x04C11DB7U;
            } else {
                crc <<= 1;
            }
        }
    }
    return crc;
}

bool writeOggPage(
    QFile *file,
    quint32 serial,
    quint32 seqNo,
    quint8 headerType,
    quint64 granulePos,
    const QList<QByteArray> &packets)
{
    QByteArray segTable;
    QByteArray body;
    for (int i = 0; i < packets.size(); ++i) {
        int len = packets.at(i).size();
        body.append(packets.at(i));
        int rem = len;
        while (rem >= 255) {
            segTable.append(static_cast<char>(255));
            rem -= 255;
        }
        segTable.append(static_cast<char>(rem));
    }

    QByteArray page;
    page.reserve(27 + segTable.size() + body.size());
    page.append("OggS", 4);
    page.append(static_cast<char>(0));          // stream_structure_version
    page.append(static_cast<char>(headerType)); // header_type_flag
    appendLe64(&page, granulePos);
    appendLe32(&page, serial);
    appendLe32(&page, seqNo);
    appendLe32(&page, 0);                       // checksum placeholder (offset 22)
    page.append(static_cast<char>(segTable.size()));
    page.append(segTable);
    page.append(body);

    const quint32 crc = oggCrc32(reinterpret_cast<const unsigned char *>(page.constData()), page.size());
    page[22] = static_cast<char>(crc & 0xFF);
    page[23] = static_cast<char>((crc >> 8) & 0xFF);
    page[24] = static_cast<char>((crc >> 16) & 0xFF);
    page[25] = static_cast<char>((crc >> 24) & 0xFF);

    return file->write(page) == page.size();
}

void closeCapturePcm(snd_pcm_t **pcm, unsigned int *amHandle)
{
    if (*pcm) {
        snd_pcm_plugin_flush(*pcm, SND_PCM_CHANNEL_CAPTURE);
        snd_pcm_close(*pcm);
        *pcm = 0;
    }
    if (*amHandle) {
        audio_manager_free_handle(*amHandle);
        *amHandle = 0;
    }
}

bool openCapturePcm(
    int desiredRate,
    snd_pcm_t **pcmOut,
    unsigned int *amOut,
    int *rateOut,
    int *voicesOut,
    int *fragOut)
{
    const int mode = SND_PCM_OPEN_CAPTURE | SND_PCM_OPEN_NONBLOCK;
    snd_pcm_t *pcm = 0;
    unsigned int am = 0;
    int card = -1;
    int dev = -1;

    int rc = audio_manager_snd_pcm_open_preferred(AUDIO_TYPE_VOICE, &pcm, &am, &card, &dev, mode);
    if (rc < 0 || !pcm) {
        rc = audio_manager_snd_pcm_open_preferred(AUDIO_TYPE_VIDEO_CHAT, &pcm, &am, &card, &dev, mode);
    }
    if (rc != 0 || !pcm) {
        return false;
    }

    snd_pcm_plugin_set_disable(pcm, PLUGIN_MMAP | PLUGIN_BUFFER_PARTIAL_BLOCKS);
    if (desiredRate != kCaptureNativeRate) {
        snd_pcm_plugin_set_src_method(pcm, 1);
    }

    snd_pcm_channel_params_t pp;
    std::memset(&pp, 0, sizeof(pp));
    pp.channel = SND_PCM_CHANNEL_CAPTURE;
    pp.mode = SND_PCM_MODE_BLOCK;
    pp.format.interleave = 1;
    pp.format.rate = desiredRate;
    pp.format.voices = 1;
    pp.format.format = SND_PCM_SFMT_S16_LE;
    pp.start_mode = SND_PCM_START_DATA;
    pp.stop_mode = SND_PCM_STOP_STOP;
    pp.buf.block.frag_size = qMax(64, (desiredRate / 50) * static_cast<int>(sizeof(opus_int16)));
    pp.buf.block.frags_min = 1;
    pp.buf.block.frags_max = 8;

    if (snd_pcm_plugin_params(pcm, &pp) < 0) {
        closeCapturePcm(&pcm, &am);
        return false;
    }

    int actualRate = desiredRate;
    int actualVoices = 1;
    int actualFrag = pp.buf.block.frag_size;
    snd_pcm_channel_setup_t setup;
    std::memset(&setup, 0, sizeof(setup));
    setup.channel = SND_PCM_CHANNEL_CAPTURE;
    if (snd_pcm_plugin_setup(pcm, &setup) == 0) {
        if (setup.format.rate > 0) actualRate = setup.format.rate;
        if (setup.format.voices > 0) actualVoices = setup.format.voices;
        if (setup.buf.block.frag_size > 0) actualFrag = setup.buf.block.frag_size;
    }
    if (snd_pcm_plugin_prepare(pcm, SND_PCM_CHANNEL_CAPTURE) < 0) {
        closeCapturePcm(&pcm, &am);
        return false;
    }

    *pcmOut = pcm;
    *amOut = am;
    *rateOut = actualRate;
    *voicesOut = actualVoices;
    *fragOut = actualFrag;
    return true;
}

} // namespace

VoiceRecorder::VoiceRecorder(QObject *parent)
    : QThread(parent)
    , m_stop(false)
    , m_durationMs(0)
{
}

VoiceRecorder::~VoiceRecorder()
{
    stopRecording();
}

bool VoiceRecorder::startRecording(const QString &outputPath)
{
    stopRecording();
    if (isRunning()) {
        return false;
    }
    {
        QMutexLocker lock(&m_mu);
        m_outputPath = outputPath;
        m_lastError.clear();
        m_durationMs = 0;
    }
    m_stop = false;
    start();
    return true;
}

void VoiceRecorder::stopRecording()
{
    m_stop = true;
    if (isRunning()) {
        wait();
    }
}

int VoiceRecorder::durationMs() const
{
    QMutexLocker lock(&m_mu);
    return m_durationMs;
}

QString VoiceRecorder::lastError() const
{
    QMutexLocker lock(&m_mu);
    return m_lastError;
}

void VoiceRecorder::run()
{
    QString outPath;
    {
        QMutexLocker lock(&m_mu);
        outPath = m_outputPath;
    }

    snd_pcm_t *capPcm = 0;
    unsigned int capAm = 0;
    int capRate = kCaptureNativeRate;
    int capVoices = 1;
    int capFrag = 1920;

    if (!openCapturePcm(kCaptureNativeRate, &capPcm, &capAm, &capRate, &capVoices, &capFrag)) {
        if (!openCapturePcm(kOpusRate, &capPcm, &capAm, &capRate, &capVoices, &capFrag)) {
            QMutexLocker lock(&m_mu);
            m_lastError = "Unable to open microphone";
            return;
        }
    }

    int opusErr = OPUS_OK;
    OpusEncoder *enc = opus_encoder_create(kOpusRate, 1, OPUS_APPLICATION_VOIP, &opusErr);
    if (!enc || opusErr != OPUS_OK) {
        closeCapturePcm(&capPcm, &capAm);
        QMutexLocker lock(&m_mu);
        m_lastError = "Unable to initialize Opus encoder";
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(24000));
    opus_encoder_ctl(enc, OPUS_SET_SIGNAL(OPUS_SIGNAL_VOICE));

    opus_int32 lookahead = 0;
    opus_encoder_ctl(enc, OPUS_GET_LOOKAHEAD(&lookahead));
    const quint16 preSkip = static_cast<quint16>(qMax(0, lookahead * 3));

    QFile outFile(outPath);
    if (!outFile.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        opus_encoder_destroy(enc);
        closeCapturePcm(&capPcm, &capAm);
        QMutexLocker lock(&m_mu);
        m_lastError = "Unable to create temporary audio file";
        return;
    }

    const quint32 serial = static_cast<quint32>(QDateTime::currentMSecsSinceEpoch() & 0xFFFFFFFFULL);
    quint32 seqNo = 0;

    // RFC 7845 Page 0: OpusHead (BOS)
    QByteArray head;
    head.append("OpusHead", 8);
    head.append(static_cast<char>(1)); // version
    head.append(static_cast<char>(1)); // mono
    appendLe16(&head, preSkip);
    appendLe32(&head, static_cast<quint32>(capRate));
    appendLe16(&head, 0);              // output gain
    head.append(static_cast<char>(0)); // mapping family 0
    writeOggPage(&outFile, serial, seqNo++, 0x02, 0, QList<QByteArray>() << head);

    // RFC 7845 Page 1: OpusTags
    QByteArray tags;
    const QByteArray vendor("Messenger10");
    tags.append("OpusTags", 8);
    appendLe32(&tags, static_cast<quint32>(vendor.size()));
    tags.append(vendor);
    appendLe32(&tags, 0);
    writeOggPage(&outFile, serial, seqNo++, 0x00, 0, QList<QByteArray>() << tags);

    QByteArray capScratch(qMax(capFrag, 2048), 0);
    QByteArray rawCapBytes;
    QByteArray capAcc;
    QVector<opus_int16> decimInBuf(kDecimTaps - 1, 0);
    opus_int16 hpfBuf[kFrameSamples];
    unsigned char opusOut[512];
    float hpfPrevX = 0.0f;
    float hpfPrevY = 0.0f;
    int consecReadErrs = 0;
    int frameCount = 0;
    quint64 granulePos = 0;
    QList<QByteArray> pendingPackets;

    while (!m_stop && frameCount < kMaxDurationFrames) {
        for (int r = 0; r < 8 && !m_stop; ++r) {
            errno = 0;
            ssize_t nread = snd_pcm_plugin_read(capPcm, capScratch.data(), static_cast<size_t>(capFrag));
            if (nread > 0) {
                rawCapBytes.append(capScratch.constData(), static_cast<int>(nread));
                consecReadErrs = 0;
            } else {
                bool isAgain = (nread == -EAGAIN) || ((nread == -1 || nread == 0) && errno == EAGAIN);
                if (isAgain) {
                    break;
                }
                consecReadErrs++;
                snd_pcm_plugin_flush(capPcm, SND_PCM_CHANNEL_CAPTURE);
                if (snd_pcm_plugin_prepare(capPcm, SND_PCM_CHANNEL_CAPTURE) < 0 || consecReadErrs > 30) {
                    m_stop = true;
                    break;
                }
                rawCapBytes.clear();
                capAcc.clear();
                decimInBuf = QVector<opus_int16>(kDecimTaps - 1, 0);
                break;
            }
        }

        const int stride = qMax(1, capVoices) * static_cast<int>(sizeof(opus_int16));
        const int wholeFrames = rawCapBytes.size() / stride;
        if (wholeFrames > 0) {
            const opus_int16 *src = reinterpret_cast<const opus_int16 *>(rawCapBytes.constData());
            QVector<opus_int16> mono(wholeFrames);
            if (capVoices <= 1) {
                std::memcpy(mono.data(), src, static_cast<size_t>(wholeFrames) * sizeof(opus_int16));
            } else {
                for (int i = 0; i < wholeFrames; ++i) {
                    int sum = 0;
                    for (int c = 0; c < capVoices; ++c) {
                        sum += src[i * capVoices + c];
                    }
                    mono[i] = static_cast<opus_int16>(sum / capVoices);
                }
            }
            rawCapBytes.remove(0, wholeFrames * stride);

            if (capRate == kCaptureNativeRate) {
                int oldSz = decimInBuf.size();
                decimInBuf.resize(oldSz + wholeFrames);
                std::memcpy(decimInBuf.data() + oldSz, mono.constData(), static_cast<size_t>(wholeFrames) * sizeof(opus_int16));
                int avail = decimInBuf.size();
                const opus_int16 *dPtr = decimInBuf.constData();
                int maxOut = (avail >= kDecimTaps) ? (((avail - kDecimTaps) / 3) + 1) : 0;
                if (maxOut > 0) {
                    QByteArray decBytes(maxOut * static_cast<int>(sizeof(opus_int16)), 0);
                    opus_int16 *dst = reinterpret_cast<opus_int16 *>(decBytes.data());
                    int outIdx = 0;
                    int idx = 0;
                    while (idx + kDecimTaps <= avail) {
                        float acc = 0.0f;
                        const opus_int16 *win = dPtr + idx;
                        for (int k = 0; k < kDecimTaps; ++k) {
                            acc += kDecimFir31[k] * static_cast<float>(win[k]);
                        }
                        int iv = static_cast<int>(acc >= 0.0f ? (acc + 0.5f) : (acc - 0.5f));
                        if (iv > 32767) iv = 32767;
                        else if (iv < -32768) iv = -32768;
                        dst[outIdx++] = static_cast<opus_int16>(iv);
                        idx += 3;
                    }
                    capAcc.append(decBytes.constData(), outIdx * static_cast<int>(sizeof(opus_int16)));
                    int rem = avail - idx;
                    if (rem > 0) {
                        std::memmove(decimInBuf.data(), decimInBuf.constData() + idx, static_cast<size_t>(rem) * sizeof(opus_int16));
                    }
                    decimInBuf.resize(rem);
                }
            } else {
                capAcc.append(reinterpret_cast<const char *>(mono.constData()), wholeFrames * static_cast<int>(sizeof(opus_int16)));
            }
        }

        while (capAcc.size() >= kFrameBytes && frameCount < kMaxDurationFrames) {
            const opus_int16 *inPcm = reinterpret_cast<const opus_int16 *>(capAcc.constData());
            for (int i = 0; i < kFrameSamples; ++i) {
                float x = static_cast<float>(inPcm[i]);
                float y = 0.96f * (hpfPrevY + x - hpfPrevX);
                hpfPrevX = x;
                hpfPrevY = y;
                float w = y * 1.15f;
                if (w > 32767.0f) w = 32767.0f;
                else if (w < -32768.0f) w = -32768.0f;
                hpfBuf[i] = static_cast<opus_int16>(w);
            }
            capAcc.remove(0, kFrameBytes);

            int encLen = opus_encode(enc, hpfBuf, kFrameSamples, opusOut, sizeof(opusOut));
            if (encLen > 0) {
                pendingPackets.append(QByteArray(reinterpret_cast<const char *>(opusOut), encLen));
                frameCount++;
                granulePos += 960ULL;
                if (pendingPackets.size() >= 25) {
                    writeOggPage(&outFile, serial, seqNo++, 0x00, granulePos, pendingPackets);
                    pendingPackets.clear();
                }
            }
        }

        usleep(12000);
    }

    if (pendingPackets.isEmpty() && frameCount == 0) {
        std::memset(hpfBuf, 0, sizeof(hpfBuf));
        int encLen = opus_encode(enc, hpfBuf, kFrameSamples, opusOut, sizeof(opusOut));
        if (encLen > 0) {
            pendingPackets.append(QByteArray(reinterpret_cast<const char *>(opusOut), encLen));
            frameCount++;
            granulePos += 960ULL;
        }
    }
    if (!pendingPackets.isEmpty()) {
        writeOggPage(&outFile, serial, seqNo++, 0x04, granulePos, pendingPackets);
    } else if (seqNo > 2) {
        // Emit empty EOS packet marker cleanly
        QList<QByteArray> emptyPkts;
        writeOggPage(&outFile, serial, seqNo++, 0x04, granulePos, emptyPkts);
    }

    outFile.flush();
    outFile.close();
    opus_encoder_destroy(enc);
    closeCapturePcm(&capPcm, &capAm);

    {
        QMutexLocker lock(&m_mu);
        m_durationMs = frameCount * 20;
    }
    qDebug() << "[VoiceRecorder] recorded frames=" << frameCount << "durationMs=" << (frameCount * 20)
             << "path=" << outPath;
}
