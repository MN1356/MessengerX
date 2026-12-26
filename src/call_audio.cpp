#include "call_audio.h"
#include "hub_integration.h"

#include <QDebug>
#include <QDir>
#include <QFile>
#include <QSettings>
#include <QVector>

#include <arpa/inet.h>
#include <audio/audio_manager_device.h>
#include <audio/audio_manager_routing.h>
#include <audio/audio_manager_volume.h>
#include <bb/platform/NotificationApplicationSettings>
#include <bb/platform/NotificationGlobalSettings>
#include <bb/platform/NotificationMode>
#include <bb/platform/NotificationPolicy>
#include <bps/vibration.h>
#include <dlfcn.h>
#include <errno.h>
#include <netinet/in.h>
#include <netinet/tcp.h>
#include <opus/opus.h>
#include <signal.h>
#include <stdint.h>
#include <sys/asoundlib.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>

#include <cmath>
#include <cstring>

namespace {

QByteArray readDaemonToken()
{
    QFile f(QDir::homePath() + "/messenger-data/api.token");
    if (!f.open(QIODevice::ReadOnly)) {
        return QByteArray();
    }
    return f.readAll().trimmed();
}

bool loadMono16Wav(const QString &path, QVector<opus_int16> *samplesOut, int *sampleRateOut)
{
    if (!samplesOut || !sampleRateOut) {
        return false;
    }
    samplesOut->clear();
    *sampleRateOut = 0;
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly)) {
        return false;
    }
    const QByteArray raw = f.readAll();
    if (raw.size() < 44 || std::memcmp(raw.constData(), "RIFF", 4) != 0 || std::memcmp(raw.constData() + 8, "WAVE", 4) != 0) {
        return false;
    }
    const unsigned char *d = reinterpret_cast<const unsigned char *>(raw.constData());
    const int total = raw.size();
    int off = 12;
    int audioFmt = 0;
    int channels = 0;
    int sampleRate = 0;
    int bitsPerSample = 0;
    int dataOff = -1;
    int dataSize = 0;
    while (off + 8 <= total) {
        const unsigned char *ch = d + off;
        const quint32 sz = static_cast<quint32>(ch[4]) |
                           (static_cast<quint32>(ch[5]) << 8) |
                           (static_cast<quint32>(ch[6]) << 16) |
                           (static_cast<quint32>(ch[7]) << 24);
        const int payload = off + 8;
        if (payload + static_cast<int>(sz) > total) {
            break;
        }
        if (std::memcmp(ch, "fmt ", 4) == 0 && sz >= 16) {
            audioFmt = d[payload] | (d[payload + 1] << 8);
            channels = d[payload + 2] | (d[payload + 3] << 8);
            sampleRate = static_cast<int>(
                static_cast<quint32>(d[payload + 4]) |
                (static_cast<quint32>(d[payload + 5]) << 8) |
                (static_cast<quint32>(d[payload + 6]) << 16) |
                (static_cast<quint32>(d[payload + 7]) << 24));
            bitsPerSample = d[payload + 14] | (d[payload + 15] << 8);
        } else if (std::memcmp(ch, "data", 4) == 0) {
            dataOff = payload;
            dataSize = static_cast<int>(sz);
            break;
        }
        off = payload + static_cast<int>(sz) + (static_cast<int>(sz) & 1);
    }
    if (audioFmt != 1 || channels != 1 || bitsPerSample != 16 || sampleRate <= 0 || dataOff < 0 || dataSize < 2) {
        return false;
    }
    const int n = dataSize / 2;
    samplesOut->resize(n);
    std::memcpy(samplesOut->data(), d + dataOff, static_cast<size_t>(n * 2));
    *sampleRateOut = sampleRate;
    return true;
}

const int kOpusRate = 16000;
const int kCaptureNativeRate = 48000;
const int kFrameSamples = 320; // 20 ms at 16 kHz
const int kFrameBytes = kFrameSamples * static_cast<int>(sizeof(opus_int16)); // 640 bytes
const int kDecimTaps = 31;
const int kTickMs = 10;

// 31-tap Blackman windowed-sinc FIR low-pass (fc = 7200 Hz @ 48 kHz; -78..-110 dB >= 12 kHz, from zola10)
const float kDecimFir31[kDecimTaps] = {
    -0.00000000f,  0.00005359f, -0.00012679f, -0.00101443f, -0.00180425f,  0.00000000f,
     0.00574443f,  0.01095402f,  0.00553639f, -0.01589604f, -0.04010544f, -0.03490185f,
     0.02784319f,  0.14081001f,  0.25291318f,  0.29998796f,  0.25291318f,  0.14081001f,
     0.02784319f, -0.03490185f, -0.04010544f, -0.01589604f,  0.00553639f,  0.01095402f,
     0.00574443f,  0.00000000f, -0.00180425f, -0.00101443f, -0.00012679f,  0.00005359f,
    -0.00000000f
};

qint64 monotonicUs()
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return static_cast<qint64>(ts.tv_sec) * 1000000LL + static_cast<qint64>(ts.tv_nsec / 1000LL);
}

bool readExact(int fd, char *dst, size_t n, volatile bool *stopFlag)
{
    size_t got = 0;
    while (got < n) {
        if (*stopFlag) {
            return false;
        }
        ssize_t r = ::recv(fd, dst + got, n - got, 0);
        if (r > 0) {
            got += static_cast<size_t>(r);
            continue;
        }
        if (r < 0 && errno == EINTR) {
            continue;
        }
        return false;
    }
    return true;
}

bool sendExact(int fd, const char *src, size_t n, volatile bool *stopFlag)
{
    size_t sent = 0;
    while (sent < n) {
        if (stopFlag && *stopFlag) {
            return false;
        }
        ssize_t w = ::send(fd, src + sent, n - sent, 0);
        if (w > 0) {
            sent += static_cast<size_t>(w);
            continue;
        }
        if (w < 0 && errno == EINTR) {
            continue;
        }
        return false;
    }
    return true;
}

bool readHttpHeader(int fd, QByteArray *hdrOut, volatile bool *stopFlag)
{
    hdrOut->clear();
    char ch = 0;
    while (hdrOut->size() < 4096) {
        if (*stopFlag) {
            return false;
        }
        ssize_t r = ::recv(fd, &ch, 1, 0);
        if (r == 1) {
            hdrOut->append(ch);
            if (hdrOut->endsWith("\r\n\r\n")) {
                return true;
            }
            continue;
        }
        if (r < 0 && errno == EINTR) {
            continue;
        }
        return false;
    }
    return false;
}

int connectLoopback(const QString &host, int port)
{
    int fd = ::socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) {
        return -1;
    }
    struct sockaddr_in addr;
    std::memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons(static_cast<uint16_t>(port));
    addr.sin_addr.s_addr = ::inet_addr(host.toAscii().constData());
    if (::connect(fd, reinterpret_cast<struct sockaddr *>(&addr), sizeof(addr)) != 0) {
        ::close(fd);
        return -1;
    }
    int one = 1;
    ::setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &one, sizeof(one));
    return fd;
}

void closePcm(snd_pcm_t **pcm, unsigned int *amHandle, bool isCapture)
{
    if (*pcm) {
        snd_pcm_plugin_flush(*pcm, isCapture ? SND_PCM_CHANNEL_CAPTURE : SND_PCM_CHANNEL_PLAYBACK);
        snd_pcm_close(*pcm);
        *pcm = 0;
    }
    if (*amHandle) {
        audio_manager_free_handle(*amHandle);
        *amHandle = 0;
    }
}

static bool isBtScoConnected()
{
    bool conn = false;
    return (audio_manager_is_device_connected(AUDIO_DEVICE_BT_SCO, &conn) == 0 && conn);
}

static bool isWiredHeadsetConnected()
{
    bool conn = false;
    if (audio_manager_is_device_connected(AUDIO_DEVICE_HEADSET, &conn) == 0 && conn) {
        return true;
    }
    conn = false;
    return (audio_manager_is_device_connected(AUDIO_DEVICE_HEADPHONE, &conn) == 0 && conn);
}

audio_manager_device_t pickPreferredCallOutput(int audioRoute)
{
    if (audioRoute == CallAudioPlayer::RouteSpeaker) {
        return AUDIO_DEVICE_SPEAKER;
    }
    if (audioRoute == CallAudioPlayer::RouteHandset) {
        return AUDIO_DEVICE_HANDSET;
    }
    if (audioRoute == CallAudioPlayer::RouteBluetooth && isBtScoConnected()) {
        return AUDIO_DEVICE_BT_SCO;
    }
    if (audioRoute == CallAudioPlayer::RouteHeadset) {
        bool conn = false;
        if (audio_manager_is_device_connected(AUDIO_DEVICE_HEADSET, &conn) == 0 && conn) {
            return AUDIO_DEVICE_HEADSET;
        }
        conn = false;
        if (audio_manager_is_device_connected(AUDIO_DEVICE_HEADPHONE, &conn) == 0 && conn) {
            return AUDIO_DEVICE_HEADPHONE;
        }
    }
    if (isBtScoConnected()) {
        return AUDIO_DEVICE_BT_SCO;
    }
    bool conn = false;
    if (audio_manager_is_device_connected(AUDIO_DEVICE_HEADSET, &conn) == 0 && conn) {
        return AUDIO_DEVICE_HEADSET;
    }
    conn = false;
    if (audio_manager_is_device_connected(AUDIO_DEVICE_HEADPHONE, &conn) == 0 && conn) {
        return AUDIO_DEVICE_HEADPHONE;
    }
    return AUDIO_DEVICE_HANDSET;
}

audio_manager_device_t pickPreferredCallInput(audio_manager_device_t outDev)
{
    if (outDev == AUDIO_DEVICE_BT_SCO) {
        return AUDIO_DEVICE_BT_SCO;
    }
    if (outDev == AUDIO_DEVICE_HEADSET) {
        return AUDIO_DEVICE_HEADSET;
    }
    return AUDIO_DEVICE_UNCHANGED;
}

bool openPcmDevice(
    bool capture,
    int audioRoute,
    int desiredRate,
    int fragsMax,
    snd_pcm_t **pcmOut,
    unsigned int *audioMgrOut,
    int *rateOut,
    int *voicesOut,
    int *fragOut,
    bool isRingtone = false)
{
    const char *dir = capture ? "capture" : "playback";
    const int mode = (capture ? SND_PCM_OPEN_CAPTURE : SND_PCM_OPEN_PLAYBACK) | SND_PCM_OPEN_NONBLOCK;
    const int channel = capture ? SND_PCM_CHANNEL_CAPTURE : SND_PCM_CHANNEL_PLAYBACK;
    const audio_manager_device_t prefOut = pickPreferredCallOutput(audioRoute);
    const bool isSpeaker = (prefOut == AUDIO_DEVICE_SPEAKER);
    const audio_manager_audio_type_t primaryType = isRingtone
        ? AUDIO_TYPE_RINGTONE
        : (isSpeaker ? AUDIO_TYPE_VIDEO_CHAT : AUDIO_TYPE_VOICE);
    audio_manager_audio_type_t actualType = primaryType;

    snd_pcm_t *pcm = 0;
    unsigned int am = 0;
    int card = -1;
    int dev = -1;
    int rc = audio_manager_snd_pcm_open_preferred(actualType, &pcm, &am, &card, &dev, mode);
    if ((rc < 0 || !pcm) && actualType != AUDIO_TYPE_VIDEO_CHAT) {
        actualType = AUDIO_TYPE_VIDEO_CHAT;
        rc = audio_manager_snd_pcm_open_preferred(actualType, &pcm, &am, &card, &dev, mode);
    }
    if (rc != 0 || !pcm) {
        qWarning() << "[CallAudio]" << dir << "audio_manager_snd_pcm_open_preferred failed:" << rc;
        return false;
    }

    if (am) {
        const audio_manager_device_t prefIn = pickPreferredCallInput(prefOut);
        if (!capture) {
            int rrc = audio_manager_set_handle_type(am, actualType, prefOut, prefIn);
            audio_manager_set_handle_routing_conditions(am, SETTINGS_RESET_ON_PREFERRED_DEVICE_DISCONNECTION);
            double outLvl = -1.0;
            bool outMuted = false;
            audio_manager_get_output_level(prefOut, &outLvl);
            audio_manager_get_output_mute(prefOut, &outMuted);
            qDebug() << "[CallAudio] playback route type=" << static_cast<int>(actualType)
                     << "dev=" << audio_manager_get_device_name(prefOut) << "rc=" << rrc
                     << "outLvl=" << outLvl << "muted=" << outMuted;
        } else if (prefIn != AUDIO_DEVICE_UNCHANGED) {
            int rrc = audio_manager_set_handle_type(am, actualType, AUDIO_DEVICE_UNCHANGED, prefIn);
            audio_manager_set_handle_routing_conditions(am, SETTINGS_RESET_ON_PREFERRED_DEVICE_DISCONNECTION);
            qDebug() << "[CallAudio] capture route type=" << static_cast<int>(actualType)
                     << "dev=" << audio_manager_get_device_name(prefIn) << "rc=" << rrc;
        }
    }

    // Bypass QNX mmap DMA ring cache staleness on both capture and playback.
    snd_pcm_plugin_set_disable(pcm, PLUGIN_MMAP | PLUGIN_BUFFER_PARTIAL_BLOCKS);
    if (capture && desiredRate != kCaptureNativeRate) {
        snd_pcm_plugin_set_src_method(pcm, 1);
    }

    snd_pcm_channel_params_t pp;
    std::memset(&pp, 0, sizeof(pp));
    pp.channel = channel;
    pp.mode = SND_PCM_MODE_BLOCK;
    pp.format.interleave = 1;
    pp.format.rate = desiredRate;
    pp.format.voices = 1;
    pp.format.format = SND_PCM_SFMT_S16_LE;
    pp.start_mode = SND_PCM_START_DATA;
    pp.stop_mode = SND_PCM_STOP_STOP;
    pp.buf.block.frag_size = qMax(64, (desiredRate / 50) * static_cast<int>(sizeof(opus_int16)));
    pp.buf.block.frags_min = 1;
    pp.buf.block.frags_max = fragsMax;

    int prc = snd_pcm_plugin_params(pcm, &pp);
    if (prc < 0) {
        qWarning() << "[CallAudio]" << dir << "snd_pcm_plugin_params failed:" << prc << "why=" << pp.why_failed;
        closePcm(&pcm, &am, capture);
        return false;
    }

    int actualRate = desiredRate;
    int actualVoices = 1;
    int actualFrag = pp.buf.block.frag_size;
    snd_pcm_channel_setup_t setup;
    std::memset(&setup, 0, sizeof(setup));
    setup.channel = channel;
    if (snd_pcm_plugin_setup(pcm, &setup) == 0) {
        if (setup.format.rate > 0) {
            actualRate = setup.format.rate;
        }
        if (setup.format.voices > 0) {
            actualVoices = setup.format.voices;
        }
        if (setup.buf.block.frag_size > 0) {
            actualFrag = setup.buf.block.frag_size;
        }
        qDebug() << "[CallAudio]" << dir << "ready card=" << card << "dev=" << dev
                 << "rate=" << actualRate << "voices=" << actualVoices
                 << "frag=" << actualFrag << "x" << setup.buf.block.frags;
    }

    if (snd_pcm_plugin_prepare(pcm, channel) < 0) {
        closePcm(&pcm, &am, capture);
        return false;
    }

    *pcmOut = pcm;
    *audioMgrOut = am;
    *rateOut = actualRate;
    *voicesOut = actualVoices;
    *fragOut = actualFrag;
    return true;
}

bool openCaptureAndPlayback(
    int audioRoute,
    snd_pcm_t **capPcm, unsigned int *capAm, int *capRate, int *capVoices, int *capFrag,
    snd_pcm_t **playPcm, unsigned int *playAm, int *playRate, int *playVoices, int *playFrag)
{
    if (!openPcmDevice(true, audioRoute, kCaptureNativeRate, 8, capPcm, capAm, capRate, capVoices, capFrag)) {
        if (!openPcmDevice(true, audioRoute, kOpusRate, 8, capPcm, capAm, capRate, capVoices, capFrag)) {
            return false;
        }
    }
    if (!openPcmDevice(false, audioRoute, kCaptureNativeRate, 12, playPcm, playAm, playRate, playVoices, playFrag)) {
        if (!openPcmDevice(false, audioRoute, kOpusRate, 12, playPcm, playAm, playRate, playVoices, playFrag)) {
            closePcm(capPcm, capAm, true);
            return false;
        }
    }
    return true;
}

QByteArray convertMono48kPcm(const char *data, int bytes, int dstRate, int dstVoices)
{
    if (!data || bytes <= 0 || dstRate <= 0 || dstVoices <= 0 ||
        (dstRate == kCaptureNativeRate && dstVoices == 1)) {
        return QByteArray(data, bytes);
    }
    const int srcSamples = bytes / static_cast<int>(sizeof(opus_int16));
    if (srcSamples <= 0) {
        return QByteArray();
    }
    int dstFrames = static_cast<int>(
        (static_cast<qint64>(srcSamples) * dstRate + (kCaptureNativeRate / 2)) / kCaptureNativeRate);
    if (dstFrames <= 0) {
        dstFrames = 1;
    }
    const opus_int16 *src = reinterpret_cast<const opus_int16 *>(data);
    QByteArray out(dstFrames * dstVoices * static_cast<int>(sizeof(opus_int16)), 0);
    opus_int16 *dst = reinterpret_cast<opus_int16 *>(out.data());
    for (int i = 0; i < dstFrames; ++i) {
        double pos = (static_cast<double>(i) * kCaptureNativeRate) / static_cast<double>(dstRate);
        int idx0 = static_cast<int>(pos);
        if (idx0 >= srcSamples) idx0 = srcSamples - 1;
        int idx1 = (idx0 + 1 < srcSamples) ? (idx0 + 1) : idx0;
        double frac = pos - static_cast<double>(idx0);
        double v = static_cast<double>(src[idx0]) * (1.0 - frac) + static_cast<double>(src[idx1]) * frac;
        if (v > 32767.0) v = 32767.0;
        else if (v < -32768.0) v = -32768.0;
        opus_int16 s16 = static_cast<opus_int16>(v);
        for (int c = 0; c < dstVoices; ++c) {
            dst[i * dstVoices + c] = s16;
        }
    }
    return out;
}

QByteArray decimate48kTo16kSimple(const char *data, int bytes)
{
    if (!data || bytes < 6) {
        return QByteArray();
    }
    const opus_int16 *src = reinterpret_cast<const opus_int16 *>(data);
    const int outSamples = (bytes / static_cast<int>(sizeof(opus_int16))) / 3;
    QByteArray out(outSamples * static_cast<int>(sizeof(opus_int16)), 0);
    opus_int16 *dst = reinterpret_cast<opus_int16 *>(out.data());
    for (int i = 0; i < outSamples; ++i) {
        int sum = static_cast<int>(src[i * 3]) + static_cast<int>(src[i * 3 + 1]) + static_cast<int>(src[i * 3 + 2]);
        dst[i] = static_cast<opus_int16>(sum / 3);
    }
    return out;
}

bool sendChunkedFrame(int fd, const unsigned char *opusData, int opusLen, volatile bool *stopFlag)
{
    if (opusLen <= 0 || opusLen > 65535) {
        return true;
    }
    int payloadLen = 2 + opusLen;
    QByteArray chunk;
    chunk.reserve(16 + payloadLen + 2);
    chunk.append(QByteArray::number(payloadLen, 16));
    chunk.append("\r\n");
    chunk.append(static_cast<char>((opusLen >> 8) & 0xff));
    chunk.append(static_cast<char>(opusLen & 0xff));
    chunk.append(reinterpret_cast<const char *>(opusData), opusLen);
    chunk.append("\r\n");
    return sendExact(fd, chunk.constData(), static_cast<size_t>(chunk.size()), stopFlag);
}

struct SpeexDsp
{
    typedef void *(*FnEchoInit)(int, int);
    typedef void (*FnEchoDestroy)(void *);
    typedef int (*FnEchoCtl)(void *, int, void *);
    typedef void (*FnEchoReset)(void *);
    typedef void (*FnEchoCancel)(void *, const void *, const void *, void *);
    typedef void *(*FnPreInit)(int, int);
    typedef void (*FnPreDestroy)(void *);
    typedef int (*FnPreCtl)(void *, int, void *);
    typedef int (*FnPreRun)(void *, void *);

    void *lib;
    void *echoState;
    void *preState;
    FnEchoInit fnEchoInit;
    FnEchoDestroy fnEchoDestroy;
    FnEchoCtl fnEchoCtl;
    FnEchoReset fnEchoReset;
    FnEchoCancel fnEchoCancel;
    FnPreInit fnPreInit;
    FnPreDestroy fnPreDestroy;
    FnPreCtl fnPreCtl;
    FnPreRun fnPreRun;
    QByteArray playFifo;
    int divergeStreak;
    unsigned int resets;

    SpeexDsp()
        : lib(0), echoState(0), preState(0)
        , fnEchoInit(0), fnEchoDestroy(0), fnEchoCtl(0), fnEchoReset(0), fnEchoCancel(0)
        , fnPreInit(0), fnPreDestroy(0), fnPreCtl(0), fnPreRun(0)
        , divergeStreak(0), resets(0)
    {}

    bool init(bool speaker)
    {
        lib = dlopen("app/native/lib/libq10dsp.so", RTLD_NOW);
        if (!lib) {
            lib = dlopen("libq10dsp.so", RTLD_NOW);
        }
        if (!lib) {
            qWarning() << "[CallAudio] libq10dsp.so not loaded:" << dlerror() << "- running without AEC";
            return false;
        }
        fnEchoInit    = reinterpret_cast<FnEchoInit>(dlsym(lib, "speex_echo_state_init"));
        fnEchoDestroy = reinterpret_cast<FnEchoDestroy>(dlsym(lib, "speex_echo_state_destroy"));
        fnEchoCtl     = reinterpret_cast<FnEchoCtl>(dlsym(lib, "speex_echo_ctl"));
        fnEchoReset   = reinterpret_cast<FnEchoReset>(dlsym(lib, "speex_echo_state_reset"));
        fnEchoCancel  = reinterpret_cast<FnEchoCancel>(dlsym(lib, "speex_echo_cancellation"));
        fnPreInit     = reinterpret_cast<FnPreInit>(dlsym(lib, "speex_preprocess_state_init"));
        fnPreDestroy  = reinterpret_cast<FnPreDestroy>(dlsym(lib, "speex_preprocess_state_destroy"));
        fnPreCtl      = reinterpret_cast<FnPreCtl>(dlsym(lib, "speex_preprocess_ctl"));
        fnPreRun      = reinterpret_cast<FnPreRun>(dlsym(lib, "speex_preprocess_run"));
        if (!createStates(speaker)) {
            qWarning() << "[CallAudio] libq10dsp.so init failed";
            close();
            return false;
        }
        qDebug() << "[CallAudio] SpeexDSP AEC+NS loaded (240ms tail)";
        return true;
    }

    bool createStates(bool speaker)
    {
        if (!fnEchoInit || !fnEchoDestroy || !fnEchoCtl || !fnEchoCancel ||
            !fnPreInit || !fnPreDestroy || !fnPreCtl || !fnPreRun) {
            return false;
        }
        echoState = fnEchoInit(kFrameSamples, kFrameSamples * 12);
        if (!echoState) {
            return false;
        }
        int sr = kOpusRate;
        fnEchoCtl(echoState, 24, &sr);
        preState = fnPreInit(kFrameSamples, kOpusRate);
        if (!preState) {
            fnEchoDestroy(echoState);
            echoState = 0;
            return false;
        }
        applyTuning(speaker);
        return true;
    }

    void applyTuning(bool speaker)
    {
        if (!preState || !fnPreCtl) {
            return;
        }
        int on = 1;
        int ns = speaker ? -14 : -12;
        int es = speaker ? -24 : -15;
        int esa = speaker ? -12 : -6;
        fnPreCtl(preState, 0, &on);
        fnPreCtl(preState, 18, &ns);
        fnPreCtl(preState, 20, &es);
        fnPreCtl(preState, 22, &esa);
        if (echoState) {
            fnPreCtl(preState, 24, echoState);
        }
    }

    void reset(bool speaker)
    {
        playFifo.clear();
        divergeStreak = 0;
        if (preState && fnPreDestroy) {
            fnPreDestroy(preState);
            preState = 0;
        }
        if (echoState && fnEchoDestroy) {
            fnEchoDestroy(echoState);
            echoState = 0;
        }
        if (lib) {
            createStates(speaker);
        }
    }

    void close()
    {
        playFifo.clear();
        if (preState && fnPreDestroy) {
            fnPreDestroy(preState);
            preState = 0;
        }
        if (echoState && fnEchoDestroy) {
            fnEchoDestroy(echoState);
            echoState = 0;
        }
        if (lib) {
            dlclose(lib);
            lib = 0;
        }
    }

    void feedPlayback(const char *pcmData, int len)
    {
        if (len <= 0 || !echoState || !preState) {
            return;
        }
        playFifo.append(pcmData, len);
        const int maxBytes = kFrameBytes * 20;
        if (playFifo.size() > maxBytes) {
            playFifo.remove(0, (playFifo.size() - maxBytes) & ~1);
        }
    }

    const opus_int16 *processCapture(
        const opus_int16 *inPcm,
        qint64 hwQueued16k,
        int capAccBytes,
        opus_int16 *outPcm,
        const opus_int16 *zeroFrame)
    {
        if (!echoState || !preState || !fnEchoCancel || !fnPreRun) {
            return inPcm;
        }
        qint64 expectedFifo = hwQueued16k + static_cast<qint64>(capAccBytes) + kFrameBytes;
        if (playFifo.size() > static_cast<int>(expectedFifo) + kFrameBytes * 2) {
            int trim = ((playFifo.size() - static_cast<int>(expectedFifo)) / kFrameBytes) * kFrameBytes;
            if (trim > 0 && trim < playFifo.size()) {
                playFifo.remove(0, trim);
            }
        } else if (expectedFifo > kFrameBytes * 2 &&
                   playFifo.size() < static_cast<int>(expectedFifo) - kFrameBytes * 2) {
            int pad = ((static_cast<int>(expectedFifo) - playFifo.size()) / kFrameBytes) * kFrameBytes;
            if (pad > 0) {
                playFifo.prepend(QByteArray(pad, 0));
            }
        }

        opus_int16 refBuf[kFrameSamples];
        const opus_int16 *refPcm = zeroFrame;
        if (playFifo.size() >= kFrameBytes) {
            std::memcpy(refBuf, playFifo.constData(), kFrameBytes);
            playFifo.remove(0, kFrameBytes);
            refPcm = refBuf;
        } else if (!playFifo.isEmpty()) {
            std::memset(refBuf, 0, kFrameBytes);
            std::memcpy(refBuf, playFifo.constData(), static_cast<size_t>(playFifo.size()));
            playFifo.clear();
            refPcm = refBuf;
        }

        fnEchoCancel(echoState, inPcm, refPcm, outPcm);
        fnPreRun(preState, outPcm);

        int inPeak = 0;
        int outPeak = 0;
        for (int s = 0; s < kFrameSamples; ++s) {
            int ai = inPcm[s] < 0 ? -static_cast<int>(inPcm[s]) : static_cast<int>(inPcm[s]);
            int ao = outPcm[s] < 0 ? -static_cast<int>(outPcm[s]) : static_cast<int>(outPcm[s]);
            if (ai > inPeak) inPeak = ai;
            if (ao > outPeak) outPeak = ao;
        }
        bool diverging = (outPeak > 8000 && outPeak > inPeak * 3 + 2000) ||
                         (outPeak >= 31000 && inPeak < 20000);
        if (diverging) {
            ++divergeStreak;
            if (divergeStreak >= 3) {
                ++resets;
                divergeStreak = 0;
                if (fnEchoReset) {
                    fnEchoReset(echoState);
                }
            }
            return inPcm;
        }
        divergeStreak = 0;
        return outPcm;
    }
};

} // namespace

CallAudioPlayer::CallAudioPlayer(QObject *parent)
    : QThread(parent)
    , m_host("127.0.0.1")
    , m_port(18080)
    , m_sockFd(-1)
    , m_txSockFd(-1)
    , m_rxReader(0)
    , m_rxEof(false)
    , m_stop(false)
    , m_muted(false)
    , m_audioRoute(RouteAuto)
    , m_reopenRequested(false)
    , m_isPassport(false)
    , m_mode(ModeIdle)
{
}

CallAudioPlayer::~CallAudioPlayer()
{
    stopPlayback();
}

void CallAudioPlayer::setMuted(bool muted)
{
    m_muted = muted;
}

void CallAudioPlayer::setPassportHeadroom(bool isPassport)
{
    m_isPassport = isPassport;
}

struct EarpieceWarmEq {
    float s0z1, s0z2;
    float s1z1, s1z2;

    EarpieceWarmEq() { reset(); }
    void reset() { s0z1 = s0z2 = s1z1 = s1z2 = 0.0f; }

    void process(opus_int16 *pcm, int count, bool isPassport) {
        if (!pcm || count <= 0) return;
        static const float S0_B0 = 1.04895f, S0_B1 = -1.85938f, S0_B2 = 0.82520f;
        static const float S0_A1 = -1.85938f, S0_A2 = 0.87421f;
        static const float S1_B0 = 0.68176f, S1_B1 = -0.01892f, S1_B2 = 0.07782f;
        static const float S1_A1 = -0.40631f, S1_A2 = 0.14697f;
        const float outGain = isPassport ? 0.79431f : (0.79431f * 0.65f);
        for (int i = 0; i < count; ++i) {
            float x0 = static_cast<float>(pcm[i]);
            float y0 = S0_B0 * x0 + s0z1;
            s0z1 = S0_B1 * x0 - S0_A1 * y0 + s0z2;
            s0z2 = S0_B2 * x0 - S0_A2 * y0;

            float y1 = S1_B0 * y0 + s1z1;
            s1z1 = S1_B1 * y0 - S1_A1 * y1 + s1z2;
            s1z2 = S1_B2 * y0 - S1_A2 * y1;

            float w = y1 * outGain;
            if (w > 24000.0f) w = 24000.0f + (w - 24000.0f) * 0.25f;
            else if (w < -24000.0f) w = -24000.0f + (w + 24000.0f) * 0.25f;
            if (w > 32767.0f) w = 32767.0f;
            else if (w < -32768.0f) w = -32768.0f;
            pcm[i] = static_cast<opus_int16>(w);
        }
    }
};

void CallAudioPlayer::setSpeaker(bool speaker)
{
    setAudioRoute(speaker ? RouteSpeaker : RouteAuto);
}

void CallAudioPlayer::setAudioRoute(int route)
{
    if (m_audioRoute != route) {
        m_audioRoute = route;
        m_reopenRequested = true;
    }
}

QStringList CallAudioPlayer::availableRoutes()
{
    QStringList list;
    if (isBtScoConnected()) {
        list.append(QLatin1String("bluetooth"));
    }
    if (isWiredHeadsetConnected()) {
        list.append(QLatin1String("headset"));
    }
    list.append(QLatin1String("speaker"));
    list.append(QLatin1String("handset"));
    return list;
}

QString CallAudioPlayer::effectiveRouteName(int requestedRoute)
{
    const audio_manager_device_t dev = pickPreferredCallOutput(requestedRoute);
    if (dev == AUDIO_DEVICE_BT_SCO) {
        return QLatin1String("bluetooth");
    }
    if (dev == AUDIO_DEVICE_HEADSET || dev == AUDIO_DEVICE_HEADPHONE) {
        return QLatin1String("headset");
    }
    if (dev == AUDIO_DEVICE_SPEAKER) {
        return QLatin1String("speaker");
    }
    return QLatin1String("handset");
}

bool CallAudioPlayer::isCallAudioRunning() const
{
    return isRunning() && m_mode == ModeCall;
}

void CallAudioPlayer::startPlayback(const QString &host, int port)
{
    stopPlayback();
    ::signal(SIGPIPE, SIG_IGN);
    {
        QMutexLocker lock(&m_mu);
        m_host = host;
        m_port = port;
        m_stop = false;
        m_rxEof = false;
        m_reopenRequested = false;
        m_mode = ModeCall;
    }
    {
        QMutexLocker rxLock(&m_rxMu);
        m_rxQueue.clear();
    }
    start();
}

void CallAudioPlayer::startTone(bool incoming)
{
    const int targetMode = incoming ? ModeRingtone : ModeRingback;
    if (isRunning() && m_mode == targetMode) {
        return;
    }
    stopPlayback();
    ::signal(SIGPIPE, SIG_IGN);
    {
        QMutexLocker lock(&m_mu);
        m_stop = false;
        m_reopenRequested = false;
        m_mode = targetMode;
    }
    start();
}

void CallAudioPlayer::stopPlayback()
{
    {
        QMutexLocker lock(&m_mu);
        m_stop = true;
        if (m_sockFd >= 0) {
            ::shutdown(m_sockFd, SHUT_RDWR);
        }
        if (m_txSockFd >= 0) {
            ::shutdown(m_txSockFd, SHUT_RDWR);
        }
    }
    if (isRunning()) {
        wait();
    }
    m_mode = ModeIdle;
}

void CallAudioPlayer::rxLoop()
{
    int fd = -1;
    {
        QMutexLocker lock(&m_mu);
        fd = m_sockFd;
    }
    if (fd < 0) {
        m_rxEof = true;
        return;
    }
    unsigned char lenBuf[2];
    while (!m_stop) {
        if (!readExact(fd, reinterpret_cast<char *>(lenBuf), 2, &m_stop)) {
            break;
        }
        int frameLen = (static_cast<int>(lenBuf[0]) << 8) | static_cast<int>(lenBuf[1]);
        if (frameLen <= 0 || frameLen > 4096) {
            qWarning() << "[CallAudio] invalid Opus frame length:" << frameLen;
            break;
        }
        QByteArray pkt(frameLen, 0);
        if (!readExact(fd, pkt.data(), static_cast<size_t>(frameLen), &m_stop)) {
            break;
        }
        QMutexLocker rxLock(&m_rxMu);
        if (m_rxQueue.size() >= 32) {
            qWarning() << "[CallAudio] rxQueue overflow, dropping packet";
            while (m_rxQueue.size() >= 32) {
                m_rxQueue.dequeue();
            }
        }
        m_rxQueue.enqueue(pkt);
    }
    m_rxEof = true;
}

void CallAudioPlayer::toneLoop()
{
    const bool incoming = (m_mode == ModeRingtone);
    int audioRoute = incoming ? static_cast<int>(RouteSpeaker) : m_audioRoute;

    bool allowVibrate = false;
    if (incoming) {
        const bool vibratePref = QSettings("Nhatu3rn", "Messenger10").value("call/vibrateOnRing", true).toBool();
        bb::platform::NotificationGlobalSettings gs;
        bb::platform::NotificationApplicationSettings appNotif;
        if (!appNotif.alertsEnabled()) {
            qDebug() << "[CallAudio] incoming alerts disabled in BB10 settings";
            return;
        }
        const bb::platform::NotificationMode::Type mode = gs.mode();
        const bool silentOrVibrate = (mode == bb::platform::NotificationMode::Silent ||
                                      mode == bb::platform::NotificationMode::Vibrate ||
                                      gs.sound() == bb::platform::NotificationPolicy::Deny ||
                                      appNotif.sound() == bb::platform::NotificationPolicy::Deny);
        if (silentOrVibrate) {
            if (vibratePref) {
                qDebug() << "[CallAudio] incoming silent/vibrate mode=" << static_cast<int>(mode) << "-> vibrating only";
                while (!m_stop) {
                    vibration_request(VIBRATION_INTENSITY_HIGH, 700);
                    for (int k = 0; k < 40 && !m_stop; ++k) {
                        msleep(50);
                    }
                }
                vibration_request(VIBRATION_INTENSITY_HIGH, 0);
            } else {
                qDebug() << "[CallAudio] incoming silent mode, vibration disabled by user";
            }
            return;
        }
        allowVibrate = vibratePref &&
                       (gs.vibrate() != bb::platform::NotificationPolicy::Deny) &&
                       (appNotif.vibrate() != bb::platform::NotificationPolicy::Deny);
    }

    snd_pcm_t *pcm = 0;
    unsigned int am = 0;
    int rate = kOpusRate;
    int voices = 1;
    int fragBytes = kFrameBytes;
    if (!openPcmDevice(false, audioRoute, kCaptureNativeRate, 4, &pcm, &am, &rate, &voices, &fragBytes, incoming)) {
        qWarning() << "[CallAudio] toneLoop openPcmDevice failed";
        return;
    }
    if (rate <= 0) {
        rate = kOpusRate;
    }
    if (voices <= 0) {
        voices = 1;
    }
    int sampleBytes = voices * static_cast<int>(sizeof(opus_int16));
    if (fragBytes < sampleBytes) {
        fragBytes = (rate / 50) * sampleBytes;
    }
    const QString toneFile = incoming ? QLatin1String("ringtone.wav") : QLatin1String("ringback.wav");
    QVector<opus_int16> wavSamples;
    int wavRate = 0;
    if (!loadMono16Wav(HubIntegration::publicAssetPath() + toneFile, &wavSamples, &wavRate)) {
        loadMono16Wav(QLatin1String("app/public/res_hub/") + toneFile, &wavSamples, &wavRate);
    }
    const bool useWav = (!wavSamples.isEmpty() && wavRate > 0);
    const double wavGain = incoming ? 1.0 : 0.55;
    const double twoPi = 6.2831853071795864769;
    const double cycleSec = incoming ? 2.0 : 3.5;
    const qint64 cycleSamples = qMax(static_cast<qint64>(1),
                                     useWav ? static_cast<qint64>((static_cast<double>(wavSamples.size()) * rate) / wavRate)
                                            : static_cast<qint64>(cycleSec * rate));
    qint64 sampleIdx = 0;
    QByteArray buf((fragBytes / sampleBytes) * sampleBytes, 0);
    int writeErrs = 0;
    qint64 totalWritten = 0;
    bool fatal = false;

    while (!m_stop && !fatal) {
        if (!incoming && m_reopenRequested) {
            m_reopenRequested = false;
            audioRoute = m_audioRoute;
            closePcm(&pcm, &am, false);
            if (!openPcmDevice(false, audioRoute, kCaptureNativeRate, 4, &pcm, &am, &rate, &voices, &fragBytes, incoming)) {
                break;
            }
            if (rate <= 0) {
                rate = kOpusRate;
            }
            if (voices <= 0) {
                voices = 1;
            }
            sampleBytes = voices * static_cast<int>(sizeof(opus_int16));
            if (fragBytes < sampleBytes) {
                fragBytes = (rate / 50) * sampleBytes;
            }
            buf.resize((fragBytes / sampleBytes) * sampleBytes);
        }

        const int curVoices = voices;
        const int curSamples = buf.size() / (curVoices * static_cast<int>(sizeof(opus_int16)));
        opus_int16 *out = reinterpret_cast<opus_int16 *>(buf.data());
        const double fadeSec = 0.010;
        for (int i = 0; i < curSamples; ++i) {
            const qint64 pos = (sampleIdx + i) % cycleSamples;
            double s = 0.0;
            if (useWav) {
                const int wCount = wavSamples.size();
                int idx = (wavRate == rate)
                    ? static_cast<int>(pos % wCount)
                    : static_cast<int>((pos * wavRate) / rate) % wCount;
                s = static_cast<double>(wavSamples.at(idx)) * wavGain;
            } else {
                const double t = static_cast<double>(pos) / static_cast<double>(rate);
                if (incoming) {
                    if (t < 0.25) {
                        double env = 1.0;
                        if (t < fadeSec) {
                            env = t / fadeSec;
                        } else if (t > 0.25 - fadeSec) {
                            env = (0.25 - t) / fadeSec;
                        }
                        s = env * 22000.0 * 0.5 * (std::sin(twoPi * 523.25 * t) + std::sin(twoPi * 659.25 * t));
                    } else if (t >= 0.32 && t < 0.65) {
                        const double dt = t - 0.32;
                        const double dur = 0.33;
                        double env = 1.0;
                        if (dt < fadeSec) {
                            env = dt / fadeSec;
                        } else if (dt > dur - fadeSec) {
                            env = (dur - dt) / fadeSec;
                        }
                        s = env * 22000.0 * 0.5 * (std::sin(twoPi * 659.25 * t) + std::sin(twoPi * 783.99 * t));
                    }
                } else if (t < 1.00) {
                    double env = 1.0;
                    if (t < fadeSec) {
                        env = t / fadeSec;
                    } else if (t > 1.00 - fadeSec) {
                        env = (1.00 - t) / fadeSec;
                    }
                    s = env * 9000.0 * 0.5 * (std::sin(twoPi * 440.0 * t) + std::sin(twoPi * 480.0 * t));
                }
            }
            const opus_int16 v = static_cast<opus_int16>(s);
            for (int ch = 0; ch < curVoices; ++ch) {
                out[i * curVoices + ch] = v;
            }
        }
        const qint64 prevIdx = sampleIdx;
        sampleIdx = (sampleIdx + curSamples) % cycleSamples;
        if (incoming && allowVibrate && (prevIdx == 0 || sampleIdx < prevIdx)) {
            vibration_request(VIBRATION_INTENSITY_MEDIUM, 500);
        }

        int off = 0;
        while (off < buf.size() && !m_stop) {
            errno = 0;
            ssize_t w = snd_pcm_plugin_write(pcm, buf.constData() + off, static_cast<size_t>(buf.size() - off));
            int werr = errno;
            if (w > 0) {
                off += static_cast<int>(w);
                totalWritten += w;
                writeErrs = 0;
                continue;
            }
            if ((w == -EAGAIN) || ((w == -1 || w == 0) && werr == EAGAIN)) {
                msleep(5);
                continue;
            }
            if (++writeErrs > 20) {
                fatal = true;
                break;
            }
            snd_pcm_plugin_flush(pcm, SND_PCM_CHANNEL_PLAYBACK);
            if (snd_pcm_plugin_prepare(pcm, SND_PCM_CHANNEL_PLAYBACK) < 0) {
                fatal = true;
                break;
            }
            msleep(5);
        }
    }

    if (incoming && allowVibrate) {
        vibration_request(VIBRATION_INTENSITY_MEDIUM, 0);
    }
    qDebug() << "[CallAudio] toneLoop ended written=" << totalWritten << "errs=" << writeErrs << "fatal=" << fatal;
    closePcm(&pcm, &am, false);
}

void CallAudioPlayer::run()
{
    if (m_mode == ModeRingtone || m_mode == ModeRingback) {
        toneLoop();
        return;
    }
    QString host;
    int port = 0;
    {
        QMutexLocker lock(&m_mu);
        host = m_host;
        port = m_port;
    }

    int rxFd = connectLoopback(host, port);
    int txFd = -1;
    RxReader *reader = 0;
    if (rxFd < 0) {
        qWarning() << "[CallAudio] rx connect() failed:" << errno;
        return;
    }
    {
        QMutexLocker lock(&m_mu);
        if (m_stop) {
            ::close(rxFd);
            return;
        }
        m_sockFd = rxFd;
    }

    {
        QByteArray tokHdr;
        const QByteArray tok = readDaemonToken();
        if (!tok.isEmpty()) {
            tokHdr = "X-MessengerX-Token: " + tok + "\r\n";
        }
        QByteArray req = QString("GET /call/audio/rx HTTP/1.0\r\nHost: %1:%2\r\n")
                             .arg(host).arg(port).toAscii() + tokHdr + "\r\n";
        if (!sendExact(rxFd, req.constData(), static_cast<size_t>(req.size()), &m_stop)) {
            qWarning() << "[CallAudio] rx send() failed:" << errno;
            goto cleanup;
        }
        QByteArray hdr;
        if (!readHttpHeader(rxFd, &hdr, &m_stop)) {
            qWarning() << "[CallAudio] failed reading HTTP response header";
            goto cleanup;
        }
        int lineEnd = hdr.indexOf("\r\n");
        QByteArray statusLine = lineEnd > 0 ? hdr.left(lineEnd) : hdr;
        if (!statusLine.contains(" 200 ")) {
            qWarning() << "[CallAudio] HTTP error:" << statusLine;
            goto cleanup;
        }
    }

    txFd = connectLoopback(host, port);
    if (txFd < 0) {
        qWarning() << "[CallAudio] tx connect() failed:" << errno;
        goto cleanup;
    }
    {
        QMutexLocker lock(&m_mu);
        if (m_stop) {
            ::close(txFd);
            goto cleanup;
        }
        m_txSockFd = txFd;
    }
    {
        QByteArray tokHdr;
        const QByteArray tok = readDaemonToken();
        if (!tok.isEmpty()) {
            tokHdr = "X-MessengerX-Token: " + tok + "\r\n";
        }
        QByteArray txReq = QString(
            "POST /call/audio/tx HTTP/1.1\r\n"
            "Host: %1:%2\r\n")
                               .arg(host).arg(port).toAscii() +
                           tokHdr +
                           "Transfer-Encoding: chunked\r\n"
                           "Content-Type: application/octet-stream\r\n\r\n";
        if (!sendExact(txFd, txReq.constData(), static_cast<size_t>(txReq.size()), &m_stop)) {
            qWarning() << "[CallAudio] tx send header failed:" << errno;
            goto cleanup;
        }
    }

    reader = new RxReader(this);
    {
        QMutexLocker lock(&m_mu);
        m_rxReader = reader;
    }
    reader->start();

    {
        double savedInLvl = -1.0;
        bool didLowerInLvl = false;
        if (audio_manager_get_input_level(AUDIO_DEVICE_DEFAULT, &savedInLvl) == 0 && savedInLvl > 65.0) {
            if (audio_manager_set_input_level(AUDIO_DEVICE_DEFAULT, 65.0) == 0) {
                didLowerInLvl = true;
                qDebug() << "[CallAudio] lowered capture inLvl" << savedInLvl << "-> 65.0";
            }
        }

        int opusErr = 0;
        OpusDecoder *dec = opus_decoder_create(kCaptureNativeRate, 1, &opusErr);
        OpusEncoder *enc = (dec && opusErr == OPUS_OK)
            ? opus_encoder_create(kOpusRate, 1, OPUS_APPLICATION_VOIP, &opusErr)
            : 0;
        if (!dec || !enc || opusErr != OPUS_OK) {
            qWarning() << "[CallAudio] opus init failed:" << opusErr;
            if (dec) opus_decoder_destroy(dec);
            if (enc) opus_encoder_destroy(enc);
            if (didLowerInLvl) audio_manager_set_input_level(AUDIO_DEVICE_DEFAULT, savedInLvl);
            goto cleanup_reader;
        }

        int audioRoute = m_audioRoute;
        bool useSpeaker = (pickPreferredCallOutput(audioRoute) == AUDIO_DEVICE_SPEAKER);
        EarpieceWarmEq earpieceEq;
        opus_decoder_ctl(dec, OPUS_SET_GAIN(0));
        opus_encoder_ctl(enc, OPUS_SET_BITRATE(28000));
        opus_encoder_ctl(enc, OPUS_SET_MAX_BANDWIDTH(OPUS_BANDWIDTH_WIDEBAND));
        opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(5));
        opus_encoder_ctl(enc, OPUS_SET_SIGNAL(OPUS_SIGNAL_VOICE));
        opus_encoder_ctl(enc, OPUS_SET_VBR(1));
        opus_encoder_ctl(enc, OPUS_SET_INBAND_FEC(1));
        opus_encoder_ctl(enc, OPUS_SET_PACKET_LOSS_PERC(5));
        opus_encoder_ctl(enc, OPUS_SET_DTX(0));

        SpeexDsp dsp;
        dsp.init(useSpeaker);

        snd_pcm_t *capPcm = 0;
        unsigned int capAm = 0;
        int capRate = kCaptureNativeRate;
        int capVoices = 1;
        int capFrag = 1920;

        snd_pcm_t *playPcm = 0;
        unsigned int playAm = 0;
        int playRate = kOpusRate;
        int playVoices = 1;
        int playFrag = kFrameBytes;

        if (!openCaptureAndPlayback(
                audioRoute, &capPcm, &capAm, &capRate, &capVoices, &capFrag,
                &playPcm, &playAm, &playRate, &playVoices, &playFrag)) {
            dsp.close();
            opus_decoder_destroy(dec);
            opus_encoder_destroy(enc);
            if (didLowerInLvl) audio_manager_set_input_level(AUDIO_DEVICE_DEFAULT, savedInLvl);
            goto cleanup_reader;
        }

        snd_pcm_channel_status_t initPlaySt;
        std::memset(&initPlaySt, 0, sizeof(initPlaySt));
        initPlaySt.channel = SND_PCM_CHANNEL_PLAYBACK;
        snd_pcm_plugin_status(playPcm, &initPlaySt);
        int playRingBytes = (initPlaySt.free > 0) ? static_cast<int>(initPlaySt.free) : (playFrag * 12);
        qint64 playQueuedUntilUs = monotonicUs();
        bool playNeedsPriming = true;
        int playEagainStreak = 0;

        QByteArray capScratch(qMax(kFrameBytes, capFrag), 0);
        QByteArray rawCapBytes;
        QByteArray capAcc;
        QVector<opus_int16> decimInBuf(kDecimTaps - 1, 0);
        opus_int16 zeroFrame[kFrameSamples];
        std::memset(zeroFrame, 0, sizeof(zeroFrame));
        opus_int16 dspOut[kFrameSamples];
        opus_int16 hpfBuf[kFrameSamples];
        const int kDecMaxSamples = 5760; // 120 ms at 48 kHz
        opus_int16 decPcmBuf[kDecMaxSamples];
        opus_int16 lastDecodedSample = 0;
        unsigned char opusOut[512];
        QByteArray pcmAcc;
        QByteArray hwPlayPending;
        const int kDecFrameBytes = (kCaptureNativeRate / 50) * static_cast<int>(sizeof(opus_int16));
        int rxFrameBytes = kDecFrameBytes;

        float hpfPrevX = 0.0f;
        float hpfPrevY = 0.0f;
        float hpf2PrevX = 0.0f;
        float hpf2PrevY = 0.0f;
        int capWarmupFrames = 8;
        int floorPadRun = 0;
        int capReadErrs = 0;
        int consecReadErrs = 0;
        int playWriteErrs = 0;
        unsigned int framesPlayed = 0;
        unsigned int framesSent = 0;
        unsigned int floorPadFrames = 0;
        unsigned int recoverCount = 0;
        unsigned int pcmDropCount = 0;
        int maxPlayPeak = 0;
        int maxCapPeak = 0;
        audio_manager_device_t activeOutDev = pickPreferredCallOutput(audioRoute);
        int routePollCounter = 0;

        while (!m_stop && !m_rxEof) {
            qint64 tickStartUs = monotonicUs();

            if (!m_reopenRequested && ++routePollCounter >= 150) {
                routePollCounter = 0;
                const audio_manager_device_t nextOut = pickPreferredCallOutput(audioRoute);
                if (nextOut != activeOutDev) {
                    qDebug() << "[CallAudio] audio route changed -> reopening PCM"
                             << audio_manager_get_device_name(activeOutDev) << "->"
                             << audio_manager_get_device_name(nextOut);
                    activeOutDev = nextOut;
                    m_reopenRequested = true;
                }
            }

            if (m_reopenRequested) {
                m_reopenRequested = false;
                audioRoute = m_audioRoute;
                activeOutDev = pickPreferredCallOutput(audioRoute);
                useSpeaker = (activeOutDev == AUDIO_DEVICE_SPEAKER);
                routePollCounter = 0;
                closePcm(&capPcm, &capAm, true);
                closePcm(&playPcm, &playAm, false);
                rawCapBytes.clear();
                capAcc.clear();
                pcmAcc.clear();
                hwPlayPending.clear();
                rxFrameBytes = kDecFrameBytes;
                {
                    QMutexLocker rxLock(&m_rxMu);
                    m_rxQueue.clear();
                }
                decimInBuf = QVector<opus_int16>(kDecimTaps - 1, 0);
                hpfPrevX = 0.0f;
                hpfPrevY = 0.0f;
                hpf2PrevX = 0.0f;
                hpf2PrevY = 0.0f;
                capWarmupFrames = 8;
                floorPadRun = 0;
                lastDecodedSample = 0;
                dsp.reset(useSpeaker);
                opus_decoder_ctl(dec, OPUS_SET_GAIN(0));
                if (!openCaptureAndPlayback(
                        audioRoute, &capPcm, &capAm, &capRate, &capVoices, &capFrag,
                        &playPcm, &playAm, &playRate, &playVoices, &playFrag)) {
                    break;
                }
                if (capScratch.size() < qMax(kFrameBytes, capFrag)) {
                    capScratch.resize(qMax(kFrameBytes, capFrag));
                }
                std::memset(&initPlaySt, 0, sizeof(initPlaySt));
                initPlaySt.channel = SND_PCM_CHANNEL_PLAYBACK;
                snd_pcm_plugin_status(playPcm, &initPlaySt);
                playRingBytes = (initPlaySt.free > 0) ? static_cast<int>(initPlaySt.free) : (playFrag * 12);
                playQueuedUntilUs = monotonicUs();
                playNeedsPriming = true;
                playEagainStreak = 0;
            }

            const int playScaleNum = qMax(1, playRate * playVoices);
            const int fragDec = (playRate == kCaptureNativeRate && playVoices == 1)
                ? playFrag
                : (qMax(64, static_cast<int>(
                    (static_cast<qint64>(playFrag) * kCaptureNativeRate + static_cast<qint64>(playScaleNum) * 2 - 1) /
                    (static_cast<qint64>(playScaleNum) * 2))) * static_cast<int>(sizeof(opus_int16)));
            const int primeHw = qMax(fragDec * 3, rxFrameBytes);
            const int targetHw = qMax(fragDec * 4, rxFrameBytes + fragDec * 2);
            const int maxHwQueuedDec = qMax(fragDec * 6, rxFrameBytes * 2 + fragDec);
            const int maxWrite = qMax(fragDec * 6, maxHwQueuedDec);

            // 1. Check live playback DAC queue before capture so AEC tracks hardware clock
            snd_pcm_channel_status_t playSt;
            std::memset(&playSt, 0, sizeof(playSt));
            playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
            bool playStOk = (snd_pcm_plugin_status(playPcm, &playSt) >= 0);
            bool needPlayRecover = false;
            if (playStOk) {
                if (playSt.status == SND_PCM_STATUS_UNDERRUN ||
                    playSt.status == SND_PCM_STATUS_OVERRUN ||
                    playSt.status >= SND_PCM_STATUS_ERROR ||
                    playSt.count < 0) {
                    needPlayRecover = true;
                }
            }
            if (needPlayRecover) {
                recoverCount++;
                if (recoverCount <= 5) {
                    qWarning() << "[CallAudio] playback recover #" << recoverCount
                               << "status=" << playSt.status << "und=" << playSt.underrun;
                }
                hwPlayPending.clear();
                snd_pcm_plugin_flush(playPcm, SND_PCM_CHANNEL_PLAYBACK);
                snd_pcm_plugin_prepare(playPcm, SND_PCM_CHANNEL_PLAYBACK);
                std::memset(&playSt, 0, sizeof(playSt));
                playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
                playStOk = (snd_pcm_plugin_status(playPcm, &playSt) >= 0);
                playQueuedUntilUs = monotonicUs();
                playNeedsPriming = true;
                playEagainStreak = 0;
                floorPadRun = 0;
                lastDecodedSample = 0;
                if (pcmAcc.size() > targetHw + kDecFrameBytes * 2) {
                    pcmAcc = pcmAcc.right(targetHw);
                }
                dsp.reset(useSpeaker);
            }

            qint64 nowPlayUs = monotonicUs();
            bool playRunning = (!playNeedsPriming && playStOk && playSt.status == SND_PCM_STATUS_RUNNING);
            qint64 hwLeadMs = 0;
            qint64 hwQueued16k = 0;
            if (playRunning) {
                if (playStOk && playRingBytes > 0 && playSt.free >= 0) {
                    qint64 ringUsed = qMax(static_cast<qint64>(0),
                        static_cast<qint64>(playRingBytes) - static_cast<qint64>(playSt.free));
                    hwLeadMs = (ringUsed * 1000LL) /
                               (static_cast<qint64>(playScaleNum) * static_cast<qint64>(sizeof(opus_int16)));
                    hwQueued16k = ((ringUsed + static_cast<qint64>(hwPlayPending.size())) * kOpusRate) / playScaleNum;
                } else {
                    qint64 hwLeadUs = (playQueuedUntilUs > nowPlayUs) ? (playQueuedUntilUs - nowPlayUs) : 0;
                    hwLeadMs = hwLeadUs / 1000LL;
                    hwQueued16k = (hwLeadUs * (kOpusRate * 2)) / 1000000LL +
                                  ((static_cast<qint64>(hwPlayPending.size()) * kOpusRate) / playScaleNum);
                }
            }

            // 2. Non-blocking capture read (up to 8 fragments/tick) -> FIR decimation -> SpeexDSP AEC -> Opus TX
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
                    capReadErrs++;
                    consecReadErrs++;
                    if (capReadErrs <= 5) {
                        qWarning() << "[CallAudio] capture read ret=" << nread << "errno=" << errno;
                    }
                    snd_pcm_plugin_flush(capPcm, SND_PCM_CHANNEL_CAPTURE);
                    if (snd_pcm_plugin_prepare(capPcm, SND_PCM_CHANNEL_CAPTURE) < 0 || consecReadErrs > 50) {
                        goto end_loop;
                    }
                    rawCapBytes.clear();
                    capAcc.clear();
                    decimInBuf = QVector<opus_int16>(kDecimTaps - 1, 0);
                    capWarmupFrames = 2;
                    dsp.reset(useSpeaker);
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

            if (capAcc.size() > kFrameBytes * 12) {
                capAcc.remove(0, ((capAcc.size() / kFrameBytes) - 12) * kFrameBytes);
            }

            int encodedThisTick = 0;
            while (capAcc.size() >= kFrameBytes && encodedThisTick < 6 && !m_stop) {
                const opus_int16 *inPcm = reinterpret_cast<const opus_int16 *>(capAcc.constData());
                const opus_int16 *cleanPcm = dsp.processCapture(inPcm, playRunning ? hwQueued16k : 0, capAcc.size(), dspOut, zeroFrame);

                // 2-stage ~150 Hz wind/breath high-pass + soft-knee mic lift
                const float micGain = useSpeaker ? 1.45f : 1.1f;
                for (int i = 0; i < kFrameSamples; ++i) {
                    float x = static_cast<float>(cleanPcm[i]);
                    float y1 = 0.945f * (hpfPrevY + x - hpfPrevX);
                    hpfPrevX = x;
                    hpfPrevY = y1;
                    float y = 0.945f * (hpf2PrevY + y1 - hpf2PrevX);
                    hpf2PrevX = y1;
                    hpf2PrevY = y;
                    float w = y * micGain;
                    if (w > 12000.0f) w = 12000.0f + (w - 12000.0f) * 0.25f;
                    else if (w < -12000.0f) w = -12000.0f + (w + 12000.0f) * 0.25f;
                    if (w > 32767.0f) w = 32767.0f;
                    else if (w < -32768.0f) w = -32768.0f;
                    hpfBuf[i] = static_cast<opus_int16>(w);
                }
                capAcc.remove(0, kFrameBytes);

                if (capWarmupFrames > 0) {
                    if (capWarmupFrames > 3) {
                        std::memset(hpfBuf, 0, kFrameBytes);
                    } else {
                        float g = static_cast<float>(4 - capWarmupFrames) * 0.25f;
                        for (int i = 0; i < kFrameSamples; ++i) {
                            hpfBuf[i] = static_cast<opus_int16>(static_cast<float>(hpfBuf[i]) * g);
                        }
                    }
                    capWarmupFrames--;
                }
                if (m_muted) {
                    std::memset(hpfBuf, 0, kFrameBytes);
                }

                int capPeak = 0;
                for (int i = 0; i < kFrameSamples; ++i) {
                    int v = hpfBuf[i] < 0 ? -static_cast<int>(hpfBuf[i]) : static_cast<int>(hpfBuf[i]);
                    if (v > capPeak) capPeak = v;
                }
                if (capPeak > maxCapPeak) maxCapPeak = capPeak;

                int encLen = opus_encode(enc, hpfBuf, kFrameSamples, opusOut, sizeof(opusOut));
                if (encLen > 0) {
                    if (!sendChunkedFrame(txFd, opusOut, encLen, &m_stop)) {
                        goto end_loop;
                    }
                    framesSent++;
                    if (framesSent == 1 || (framesSent % 250) == 0) {
                        qDebug() << "[CallAudio] tx frame=" << framesSent << "encLen=" << encLen
                                 << "capRate=" << capRate << "capPeak=" << capPeak
                                 << "maxCapPeak=" << maxCapPeak << "aecRst=" << dsp.resets;
                    }
                }
                encodedThisTick++;
            }

            // 3. Pop queued RX Opus frames -> native 48 kHz Opus decode -> playback buffer
            int decodedThisTick = 0;
            while (pcmAcc.size() < targetHw + kDecFrameBytes * 6 && decodedThisTick < 10) {
                QByteArray pkt;
                {
                    QMutexLocker rxLock(&m_rxMu);
                    if (m_rxQueue.isEmpty()) {
                        break;
                    }
                    pkt = m_rxQueue.dequeue();
                }
                int samples = opus_decode(
                    dec,
                    reinterpret_cast<const unsigned char *>(pkt.constData()),
                    pkt.size(),
                    decPcmBuf,
                    kDecMaxSamples,
                    0);
                if (samples <= 0) {
                    continue;
                }
                int decodedBytes = samples * static_cast<int>(sizeof(opus_int16));
                if (decodedBytes > rxFrameBytes && decodedBytes <= kDecMaxSamples * 2) {
                    rxFrameBytes = decodedBytes;
                }
                floorPadRun = 0;
                if (useSpeaker) {
                    const float playGain = 1.4f;
                    for (int i = 0; i < samples; ++i) {
                        float w = static_cast<float>(decPcmBuf[i]) * playGain;
                        if (w > 16000.0f) {
                            w = 16000.0f + (w - 16000.0f) * 0.25f;
                        } else if (w < -16000.0f) {
                            w = -16000.0f + (w + 16000.0f) * 0.25f;
                        }
                        if (w > 26000.0f) w = 26000.0f;
                        else if (w < -26000.0f) w = -26000.0f;
                        decPcmBuf[i] = static_cast<opus_int16>(w);
                    }
                } else {
                    earpieceEq.process(decPcmBuf, samples, m_isPassport);
                }
                int peakAbs = 0;
                for (int i = 0; i < samples; ++i) {
                    int v = decPcmBuf[i] < 0 ? -static_cast<int>(decPcmBuf[i]) : static_cast<int>(decPcmBuf[i]);
                    if (v > peakAbs) peakAbs = v;
                }
                if (peakAbs > maxPlayPeak) maxPlayPeak = peakAbs;
                lastDecodedSample = decPcmBuf[samples - 1];
                pcmAcc.append(reinterpret_cast<const char *>(decPcmBuf), samples * static_cast<int>(sizeof(opus_int16)));
                framesPlayed++;
                if (framesPlayed == 1 || (framesPlayed % 100) == 0) {
                    unsigned int tocByte = pkt.isEmpty() ? 0u : static_cast<unsigned int>(static_cast<unsigned char>(pkt.at(0)));
                    qDebug() << "[CallAudio] rx frame=" << framesPlayed << "samples=" << samples
                             << "pktLen=" << pkt.size() << "toc=" << tocByte
                             << "peak=" << peakAbs << "hwQ=" << hwQueued16k
                             << "cnt=" << (playStOk ? playSt.count : -1)
                             << "free=" << (playStOk ? playSt.free : -1)
                             << "st=" << playSt.status << "rec=" << recoverCount
                             << "drop=" << pcmDropCount << "flr=" << floorPadFrames;
                }
                decodedThisTick++;
            }
            if (pcmAcc.size() > targetHw + qMax(fragDec * 6, rxFrameBytes * 4)) {
                pcmDropCount++;
                pcmAcc = pcmAcc.right(targetHw);
            }

            // Refresh live ALSA playback status right before safety floor & write
            std::memset(&playSt, 0, sizeof(playSt));
            playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
            playStOk = (snd_pcm_plugin_status(playPcm, &playSt) >= 0);
            nowPlayUs = monotonicUs();
            playRunning = (!playNeedsPriming && playStOk && playSt.status == SND_PCM_STATUS_RUNNING);
            qint64 hwQueuedDec = 0;
            if (playRunning) {
                if (playRingBytes > 0 && playSt.free >= 0) {
                    qint64 ringUsed = qMax(static_cast<qint64>(0),
                        static_cast<qint64>(playRingBytes) - static_cast<qint64>(playSt.free));
                    hwLeadMs = (ringUsed * 1000LL) /
                               (static_cast<qint64>(playScaleNum) * static_cast<qint64>(sizeof(opus_int16)));
                    hwQueuedDec = ((ringUsed + static_cast<qint64>(hwPlayPending.size())) * kCaptureNativeRate) / playScaleNum;
                } else {
                    qint64 hwLeadUs = (playQueuedUntilUs > nowPlayUs) ? (playQueuedUntilUs - nowPlayUs) : 0;
                    hwLeadMs = hwLeadUs / 1000LL;
                    hwQueuedDec = (hwLeadUs * (kCaptureNativeRate * 2)) / 1000000LL +
                                  ((static_cast<qint64>(hwPlayPending.size()) * kCaptureNativeRate) / playScaleNum);
                }
            }

            // 4. Anti-underrun safety floor
            if (playRunning && hwLeadMs < 95 && pcmAcc.size() < fragDec) {
                const int padLen = (hwLeadMs < 55) ? (fragDec * 2) : fragDec;
                QByteArray padBytes(padLen, 0);
                opus_int16 *padPtr = reinterpret_cast<opus_int16 *>(padBytes.data());
                int padSamples = padLen / static_cast<int>(sizeof(opus_int16));
                floorPadRun++;
                floorPadFrames++;
                if (floorPadRun == 1 && lastDecodedSample != 0) {
                    int fadeSamples = qMin(padSamples, 192);
                    for (int i = 0; i < fadeSamples; ++i) {
                        float fade = static_cast<float>(fadeSamples - i) / static_cast<float>(fadeSamples + 1);
                        padPtr[i] = static_cast<opus_int16>(static_cast<float>(lastDecodedSample) * fade);
                    }
                }
                lastDecodedSample = 0;
                pcmAcc.append(padBytes);
            }

            // 5. Hardware-locked fragment-aligned playback write + SpeexDSP reference feed
            for (int wIter = 0; wIter < 8 && !m_stop; ++wIter) {
                if (hwPlayPending.size() < playFrag) {
                    if (pcmAcc.isEmpty()) {
                        break;
                    }
                    int room = playNeedsPriming ? primeHw : qMax(0, maxHwQueuedDec - static_cast<int>(hwQueuedDec));
                    int minChunk = playNeedsPriming ? primeHw : fragDec;
                    if (room < minChunk || pcmAcc.size() < minChunk) {
                        break;
                    }
                    int rawTake = qMin(pcmAcc.size(), qMin(maxWrite, room));
                    int toTake = (rawTake / fragDec) * fragDec;
                    if (toTake <= 0) {
                        break;
                    }
                    QByteArray aecRef16k = decimate48kTo16kSimple(pcmAcc.constData(), toTake);
                    if (!aecRef16k.isEmpty()) {
                        dsp.feedPlayback(aecRef16k.constData(), aecRef16k.size());
                    }
                    hwPlayPending.append(convertMono48kPcm(pcmAcc.constData(), toTake, playRate, playVoices));
                    pcmAcc.remove(0, toTake);
                    hwQueuedDec += toTake;
                }
                if (hwPlayPending.size() < playFrag) {
                    break;
                }
                errno = 0;
                ssize_t w = snd_pcm_plugin_write(playPcm, hwPlayPending.constData(), static_cast<size_t>(playFrag));
                int werr = errno;
                if (w > 0) {
                    playEagainStreak = 0;
                    qint64 wUs = (static_cast<qint64>(w) * 1000000LL) /
                                 (static_cast<qint64>(playScaleNum) * static_cast<qint64>(sizeof(opus_int16)));
                    qint64 curUs = monotonicUs();
                    if (playQueuedUntilUs < curUs) {
                        playQueuedUntilUs = curUs;
                    }
                    playQueuedUntilUs += wUs;
                    hwPlayPending.remove(0, static_cast<int>(w));
                    if (playNeedsPriming && hwPlayPending.size() < playFrag) {
                        std::memset(&playSt, 0, sizeof(playSt));
                        playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
                        if (snd_pcm_plugin_status(playPcm, &playSt) >= 0) {
                            if (playSt.status == SND_PCM_STATUS_RUNNING) {
                                playNeedsPriming = false;
                            }
                        }
                    }
                    continue;
                }
                bool isAgain = (w == -EAGAIN) || ((w == -1 || w == 0) && werr == EAGAIN);
                if (isAgain) {
                    if (playNeedsPriming) {
                        std::memset(&playSt, 0, sizeof(playSt));
                        playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
                        if (snd_pcm_plugin_status(playPcm, &playSt) >= 0 &&
                            playSt.status == SND_PCM_STATUS_RUNNING) {
                            playNeedsPriming = false;
                        }
                    }
                    if (++playEagainStreak >= 15 && hwQueued16k == 0) {
                        qWarning() << "[CallAudio] playback EAGAIN streak reset";
                        hwPlayPending.clear();
                        snd_pcm_plugin_flush(playPcm, SND_PCM_CHANNEL_PLAYBACK);
                        snd_pcm_plugin_prepare(playPcm, SND_PCM_CHANNEL_PLAYBACK);
                        std::memset(&playSt, 0, sizeof(playSt));
                        playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
                        playStOk = (snd_pcm_plugin_status(playPcm, &playSt) >= 0);
                        playQueuedUntilUs = monotonicUs();
                        playNeedsPriming = true;
                        playEagainStreak = 0;
                        dsp.reset(useSpeaker);
                    }
                    break;
                }
                playWriteErrs++;
                if (playWriteErrs <= 5) {
                    qWarning() << "[CallAudio] playback write ret=" << w << "errno=" << werr;
                }
                hwPlayPending.clear();
                snd_pcm_plugin_flush(playPcm, SND_PCM_CHANNEL_PLAYBACK);
                if (snd_pcm_plugin_prepare(playPcm, SND_PCM_CHANNEL_PLAYBACK) < 0 || playWriteErrs > 50) {
                    goto end_loop;
                }
                std::memset(&playSt, 0, sizeof(playSt));
                playSt.channel = SND_PCM_CHANNEL_PLAYBACK;
                playStOk = (snd_pcm_plugin_status(playPcm, &playSt) >= 0);
                playQueuedUntilUs = monotonicUs();
                playNeedsPriming = true;
                dsp.reset(useSpeaker);
                break;
            }

            int elapsedUs = static_cast<int>(monotonicUs() - tickStartUs);
            if (elapsedUs < kTickMs * 1000 && !m_stop) {
                usleep(static_cast<useconds_t>(kTickMs * 1000 - elapsedUs));
            }
        }

    end_loop:
        qDebug() << "[CallAudio] ended rx=" << framesPlayed << "tx=" << framesSent
                 << "flr=" << floorPadFrames << "rec=" << recoverCount << "drop=" << pcmDropCount
                 << "aecRst=" << dsp.resets << "maxPlay=" << maxPlayPeak << "maxCap=" << maxCapPeak;
        closePcm(&capPcm, &capAm, true);
        closePcm(&playPcm, &playAm, false);
        dsp.close();
        opus_decoder_destroy(dec);
        opus_encoder_destroy(enc);
        if (didLowerInLvl) {
            audio_manager_set_input_level(AUDIO_DEVICE_DEFAULT, savedInLvl);
        }
        ::send(txFd, "0\r\n\r\n", 5, 0);
    }

cleanup_reader:
    {
        QMutexLocker lock(&m_mu);
        m_stop = true;
        if (m_sockFd >= 0) {
            ::shutdown(m_sockFd, SHUT_RDWR);
        }
    }
    if (reader) {
        reader->wait();
        {
            QMutexLocker lock(&m_mu);
            if (m_rxReader == reader) {
                m_rxReader = 0;
            }
        }
        delete reader;
    }

cleanup:
    {
        QMutexLocker lock(&m_mu);
        m_stop = true;
        if (m_txSockFd >= 0) {
            ::shutdown(m_txSockFd, SHUT_RDWR);
            ::close(m_txSockFd);
            m_txSockFd = -1;
        }
        if (m_sockFd >= 0) {
            ::shutdown(m_sockFd, SHUT_RDWR);
            ::close(m_sockFd);
            m_sockFd = -1;
        }
    }
    qDebug() << "[CallAudio] stopped";
}
