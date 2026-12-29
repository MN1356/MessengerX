#include "call_video.h"

#include <QDebug>
#include <QDir>
#include <QFile>
#include <QWaitCondition>

#include <arpa/inet.h>
#include <camera/camera_api.h>
#include <camera/camera_encoder.h>
#include <camera/camera_h264avc.h>
#include <dlfcn.h>
#include <errno.h>
#include <netinet/in.h>
#ifdef __QNXNTO__
#include <sched.h>
#endif
#include <netinet/tcp.h>
#include <signal.h>
#include <stdint.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>

#include <cstdlib>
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

typedef void *(*FnDecOpen)();
typedef void (*FnDecClose)(void *ctx);
typedef int (*FnDecFrame)(void *ctx, const char *h264, int len,
                          char *rgbxOut, int maxOut, int *outW, int *outH);

const int kMaxVideoFrameBytes = 1024 * 1024;
const int kMaxTxFrameBytes = 512 * 1024;
const int kMaxRgbxBytes = 1280 * 720 * 4;

QMutex g_videoDecMu;
void *g_videoLibHandle = 0;

void *safeDlopenVideo()
{
    return q10VideoLibraryHandle();
}

void safeDlcloseVideo(void *)
{
    // Kept loaded for process lifetime so concurrent decoders (CallVideoPlayer + Mp4GifWorker)
    // never dlclose libq10video.so out from under each other.
}

void *safeDecOpen(FnDecOpen fn)
{
    if (!fn) {
        return 0;
    }
    QMutexLocker lock(&g_videoDecMu);
    return fn();
}

void safeDecClose(FnDecClose fn, void *dec)
{
    if (!fn || !dec) {
        return;
    }
    QMutexLocker lock(&g_videoDecMu);
    fn(dec);
}

qint64 videoMonotonicMs()
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return static_cast<qint64>(ts.tv_sec) * 1000LL + static_cast<qint64>(ts.tv_nsec / 1000000LL);
}

int clampByte(int v)
{
    return v < 0 ? 0 : (v > 255 ? 255 : v);
}

class NativeCameraCapture
{
public:
    explicit NativeCameraCapture(CallVideoPlayer *owner)
        : m_owner(owner)
        , m_handle(CAMERA_HANDLE_INVALID)
        , m_open(false)
        , m_vfStarted(false)
        , m_encStarted(false)
        , m_width(0)
        , m_height(0)
        , m_fps(15.0)
        , m_lastPreviewMs(0)
        , m_loggedVfFmt(false)
        , m_head(0)
        , m_tail(0)
        , m_count(0)
    {
    }

    ~NativeCameraCapture()
    {
        close();
    }

    bool isOpen() const { return m_open && m_encStarted; }
    int width() const { return m_width; }
    int height() const { return m_height; }

    bool open(bool front)
    {
        close();
        camera_unit_t unit = front ? CAMERA_UNIT_FRONT : CAMERA_UNIT_REAR;
        if (camera_open(unit, CAMERA_MODE_RW, &m_handle) != CAMERA_EOK) {
            qWarning() << "[CallVideoTX] camera_open failed front=" << front;
            m_handle = CAMERA_HANDLE_INVALID;
            return false;
        }
        m_open = true;

        if (camera_set_vf_mode(m_handle, CAMERA_VFMODE_VIDEO) != CAMERA_EOK) {
            close();
            return false;
        }

        camera_res_t res[64];
        uint32_t numRes = 0;
        if (camera_get_supported_vf_resolutions(m_handle, 64, &numRes, res) != CAMERA_EOK || numRes == 0) {
            close();
            return false;
        }
        if (numRes > 64) {
            numRes = 64;
        }

        int bestIdx = -1;
        int bestDist = 0x7fffffff;
        for (uint32_t i = 0; i < numRes; ++i) {
            int w = static_cast<int>(res[i].width);
            int h = static_cast<int>(res[i].height);
            if (w >= 480 && w <= 720 && h >= 360 && h <= 720) {
                int dist = std::abs(w - 640) + std::abs(h - 480);
                if (dist < bestDist) {
                    bestDist = dist;
                    bestIdx = static_cast<int>(i);
                }
            }
        }
        if (bestIdx < 0) {
            int bestArea = -1;
            for (uint32_t i = 0; i < numRes; ++i) {
                int w = static_cast<int>(res[i].width);
                int h = static_cast<int>(res[i].height);
                if (w <= 720 && h <= 720 && (w * h) > bestArea) {
                    bestArea = w * h;
                    bestIdx = static_cast<int>(i);
                }
            }
        }
        if (bestIdx < 0) {
            bestIdx = 0;
        }

        uint32_t w = res[bestIdx].width;
        uint32_t h = res[bestIdx].height;
        double fps = 15.0;
        camera_error_t vfErr = camera_set_vf_property(
            m_handle,
            CAMERA_IMGPROP_CREATEWINDOW, 0,
            CAMERA_IMGPROP_WIDTH, w,
            CAMERA_IMGPROP_HEIGHT, h,
            CAMERA_IMGPROP_FRAMERATE, fps,
            CAMERA_IMGPROP_FORMAT, CAMERA_FRAMETYPE_NV12);
        if (vfErr != CAMERA_EOK) {
            vfErr = camera_set_vf_property(
                m_handle,
                CAMERA_IMGPROP_CREATEWINDOW, 0,
                CAMERA_IMGPROP_WIDTH, w,
                CAMERA_IMGPROP_HEIGHT, h,
                CAMERA_IMGPROP_FRAMERATE, fps);
        }
        if (vfErr != CAMERA_EOK) {
            qWarning() << "[CallVideoTX] camera_set_vf_property failed:" << vfErr << w << "x" << h;
            close();
            return false;
        }

        camera_error_t vidErr = camera_set_video_property(
            m_handle,
            CAMERA_IMGPROP_WIDTH, w,
            CAMERA_IMGPROP_HEIGHT, h,
            CAMERA_IMGPROP_FRAMERATE, fps,
            CAMERA_IMGPROP_VIDEOCODEC, CAMERA_VIDEOCODEC_H264,
            CAMERA_IMGPROP_AUDIOCODEC, CAMERA_AUDIOCODEC_NONE);
        if (vidErr != CAMERA_EOK) {
            qWarning() << "[CallVideoTX] camera_set_video_property failed:" << vidErr;
            close();
            return false;
        }

        uint32_t bitrate = 650000;
        camera_error_t encParamErr = camera_set_videoencoder_parameter(
            m_handle,
            CAMERA_H264AVC_BITRATE, bitrate,
            CAMERA_H264AVC_KEYFRAMEINTERVAL, static_cast<uint32_t>(15),
            CAMERA_H264AVC_PROFILE, CAMERA_H264AVC_PROFILE_BASELINE,
            CAMERA_H264AVC_RATECONTROL, CAMERA_H264AVC_RATECONTROL_CBR);
        if (encParamErr != CAMERA_EOK) {
            encParamErr = camera_set_videoencoder_parameter(
                m_handle,
                CAMERA_H264AVC_BITRATE, bitrate,
                CAMERA_H264AVC_KEYFRAMEINTERVAL, static_cast<uint32_t>(15),
                CAMERA_H264AVC_PROFILE, CAMERA_H264AVC_PROFILE_BASELINE);
            if (encParamErr != CAMERA_EOK) {
                qWarning() << "[CallVideoTX] videoencoder_parameter fallback warning:" << encParamErr;
            }
        }

        if (camera_start_viewfinder(m_handle, &NativeCameraCapture::onViewfinder, 0, this) != CAMERA_EOK) {
            qWarning() << "[CallVideoTX] camera_start_viewfinder failed";
            close();
            return false;
        }
        m_vfStarted = true;

        if (camera_start_encode(m_handle, 0, &NativeCameraCapture::onEncoded, 0, 0, this) != CAMERA_EOK) {
            qWarning() << "[CallVideoTX] camera_start_encode failed";
            close();
            return false;
        }
        m_encStarted = true;
        m_width = static_cast<int>(w);
        m_height = static_cast<int>(h);
        m_fps = fps;
        qDebug() << "[CallVideoTX] Hardware camera opened: front=" << front
                 << m_width << "x" << m_height << "fps=" << m_fps << "bitrate=" << bitrate;
        return true;
    }

    int read(QByteArray &out, qint64 *outTs, int *outIsKey, int waitMs)
    {
        QMutexLocker lock(&m_ringMu);
        if (m_count <= 0 && waitMs > 0) {
            m_ringCv.wait(&m_ringMu, static_cast<unsigned long>(waitMs));
        }
        if (m_count <= 0) {
            return 0;
        }
        Slot &s = m_slots[m_head];
        out.swap(s.data);
        s.data.clear();
        if (outTs) *outTs = s.ts;
        if (outIsKey) *outIsKey = s.isKey;
        m_head = (m_head + 1) % kRingCap;
        m_count--;
        return out.size();
    }

    void wake()
    {
        QMutexLocker lock(&m_ringMu);
        m_ringCv.wakeAll();
    }

    void close()
    {
        if (m_encStarted) {
            camera_stop_encode(m_handle);
            m_encStarted = false;
        }
        if (m_vfStarted) {
            camera_stop_viewfinder(m_handle);
            m_vfStarted = false;
        }
        if (m_open) {
            camera_close(m_handle);
            m_handle = CAMERA_HANDLE_INVALID;
            m_open = false;
        }
        QMutexLocker lock(&m_ringMu);
        for (int i = 0; i < kRingCap; ++i) {
            m_slots[i].data.clear();
        }
        m_head = 0;
        m_tail = 0;
        m_count = 0;
        m_width = 0;
        m_height = 0;
        m_lastPreviewMs = 0;
        m_loggedVfFmt = false;
        m_ringCv.wakeAll();
    }

private:
    static const int kRingCap = 2;

    struct Slot {
        QByteArray data;
        qint64 ts;
        int isKey;
        Slot() : ts(0), isKey(0) {}
    };

    static void onViewfinder(camera_handle_t, camera_buffer_t *buf, void *arg)
    {
        NativeCameraCapture *self = reinterpret_cast<NativeCameraCapture *>(arg);
        if (!self || !self->m_owner || !buf || !buf->framebuf) {
            return;
        }
        if (!self->m_loggedVfFmt) {
            self->m_loggedVfFmt = true;
            qDebug() << "[CallVideoTX] first vf frametype=" << static_cast<int>(buf->frametype);
        }
        qint64 nowMs = videoMonotonicMs();
        if ((nowMs - self->m_lastPreviewMs) < 80) {
            return;
        }
        if (buf->frametype == CAMERA_FRAMETYPE_NV12) {
            int w = static_cast<int>(buf->framedesc.nv12.width);
            int h = static_cast<int>(buf->framedesc.nv12.height);
            int stride = static_cast<int>(buf->framedesc.nv12.stride);
            int64_t uvOff = buf->framedesc.nv12.uv_offset;
            int uvStride = static_cast<int>(buf->framedesc.nv12.uv_stride);
            if (w < 2 || h < 2 || stride < w || uvOff <= 0 || uvStride < w) {
                return;
            }
            self->m_lastPreviewMs = nowMs;
            const int outW = w / 2;
            const int outH = h / 2;
            QByteArray rgbx(outW * outH * 4, 0);
            unsigned char *dst = reinterpret_cast<unsigned char *>(rgbx.data());
            const unsigned char *yBase = buf->framebuf;
            const unsigned char *uvBase = buf->framebuf + uvOff;
            for (int dy = 0; dy < outH; ++dy) {
                const unsigned char *yRow = yBase + (dy * 2) * stride;
                const unsigned char *uvRow = uvBase + dy * uvStride;
                unsigned char *outRow = dst + dy * outW * 4;
                for (int dx = 0; dx < outW; ++dx) {
                    int c = static_cast<int>(yRow[dx * 2]) - 16;
                    int d = static_cast<int>(uvRow[dx * 2]) - 128;
                    int e = static_cast<int>(uvRow[dx * 2 + 1]) - 128;
                    int yMul = 298 * c;
                    outRow[dx * 4 + 0] = static_cast<unsigned char>(clampByte((yMul + 409 * e + 128) >> 8));
                    outRow[dx * 4 + 1] = static_cast<unsigned char>(clampByte((yMul - 100 * d - 208 * e + 128) >> 8));
                    outRow[dx * 4 + 2] = static_cast<unsigned char>(clampByte((yMul + 516 * d + 128) >> 8));
                    outRow[dx * 4 + 3] = 0xff;
                }
            }
            self->m_owner->postLocalFrame(rgbx, outW, outH);
        } else if (buf->frametype == CAMERA_FRAMETYPE_CBYCRY) {
            int w = static_cast<int>(buf->framedesc.cbycry.width);
            int h = static_cast<int>(buf->framedesc.cbycry.height);
            int stride = static_cast<int>(buf->framedesc.cbycry.stride);
            if (w < 2 || h < 2 || stride < w * 2) {
                return;
            }
            self->m_lastPreviewMs = nowMs;
            const int outW = w / 2;
            const int outH = h / 2;
            QByteArray rgbx(outW * outH * 4, 0);
            unsigned char *dst = reinterpret_cast<unsigned char *>(rgbx.data());
            for (int dy = 0; dy < outH; ++dy) {
                const unsigned char *row = buf->framebuf + (dy * 2) * stride;
                unsigned char *outRow = dst + dy * outW * 4;
                for (int dx = 0; dx < outW; ++dx) {
                    const unsigned char *p = row + dx * 4;
                    int d = static_cast<int>(p[0]) - 128;
                    int c = static_cast<int>(p[1]) - 16;
                    int e = static_cast<int>(p[2]) - 128;
                    int yMul = 298 * c;
                    outRow[dx * 4 + 0] = static_cast<unsigned char>(clampByte((yMul + 409 * e + 128) >> 8));
                    outRow[dx * 4 + 1] = static_cast<unsigned char>(clampByte((yMul - 100 * d - 208 * e + 128) >> 8));
                    outRow[dx * 4 + 2] = static_cast<unsigned char>(clampByte((yMul + 516 * d + 128) >> 8));
                    outRow[dx * 4 + 3] = 0xff;
                }
            }
            self->m_owner->postLocalFrame(rgbx, outW, outH);
        } else if (buf->frametype == CAMERA_FRAMETYPE_RGB8888) {
            int w = static_cast<int>(buf->framedesc.rgb8888.width);
            int h = static_cast<int>(buf->framedesc.rgb8888.height);
            int stride = static_cast<int>(buf->framedesc.rgb8888.stride);
            if (w < 2 || h < 2 || stride < w * 4) {
                return;
            }
            self->m_lastPreviewMs = nowMs;
            const int outW = w / 2;
            const int outH = h / 2;
            QByteArray rgbx(outW * outH * 4, 0);
            unsigned char *dst = reinterpret_cast<unsigned char *>(rgbx.data());
            for (int dy = 0; dy < outH; ++dy) {
                const unsigned char *row = buf->framebuf + (dy * 2) * stride;
                unsigned char *outRow = dst + dy * outW * 4;
                for (int dx = 0; dx < outW; ++dx) {
                    const unsigned char *p = row + (dx * 2) * 4;
                    outRow[dx * 4 + 0] = p[2];
                    outRow[dx * 4 + 1] = p[1];
                    outRow[dx * 4 + 2] = p[0];
                    outRow[dx * 4 + 3] = 0xff;
                }
            }
            self->m_owner->postLocalFrame(rgbx, outW, outH);
        }
    }

    static void onEncoded(camera_handle_t, camera_buffer_t *buf, void *arg)
    {
        NativeCameraCapture *self = reinterpret_cast<NativeCameraCapture *>(arg);
        if (!self || !buf || buf->frametype != CAMERA_FRAMETYPE_COMPRESSEDVIDEO || !buf->framebuf) {
            return;
        }
        uint64_t sz = buf->framedesc.compvid.bufsize;
        if (sz == 0 || sz > static_cast<uint64_t>(kMaxTxFrameBytes)) {
            return;
        }
        QMutexLocker lock(&self->m_ringMu);
        if (self->m_count == kRingCap) {
            self->m_head = (self->m_head + 1) % kRingCap;
            self->m_count--;
        }
        Slot &s = self->m_slots[self->m_tail];
        s.data.resize(static_cast<int>(sz));
        std::memcpy(s.data.data(), buf->framebuf, static_cast<size_t>(sz));
        s.ts = static_cast<qint64>(buf->frametimestamp);
        s.isKey = buf->framedesc.compvid.keyframe ? 1 : 0;
        self->m_tail = (self->m_tail + 1) % kRingCap;
        self->m_count++;
        self->m_ringCv.wakeOne();
    }

    CallVideoPlayer *m_owner;
    camera_handle_t m_handle;
    bool m_open;
    bool m_vfStarted;
    bool m_encStarted;
    int m_width;
    int m_height;
    double m_fps;
    qint64 m_lastPreviewMs;
    bool m_loggedVfFmt;
    QMutex m_ringMu;
    QWaitCondition m_ringCv;
    Slot m_slots[kRingCap];
    int m_head;
    int m_tail;
    int m_count;
};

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

bool sendChunkedVideoFrame(int fd, const char *data, int len, volatile bool *stopFlag)
{
    if (len <= 0 || len > kMaxTxFrameBytes) {
        return true;
    }
    int payloadLen = 4 + len;
    QByteArray chunk;
    chunk.reserve(16 + payloadLen + 2);
    chunk.append(QByteArray::number(payloadLen, 16));
    chunk.append("\r\n");
    chunk.append(static_cast<char>((len >> 24) & 0xff));
    chunk.append(static_cast<char>((len >> 16) & 0xff));
    chunk.append(static_cast<char>((len >> 8) & 0xff));
    chunk.append(static_cast<char>(len & 0xff));
    chunk.append(data, len);
    chunk.append("\r\n");
    return sendExact(fd, chunk.constData(), static_cast<size_t>(chunk.size()), stopFlag);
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

} // namespace

class CameraTxWorker : public QThread
{
public:
    CameraTxWorker(CallVideoPlayer *owner, const QString &host, int port, bool enableTxStream = true)
        : QThread(owner)
        , m_owner(owner)
        , m_host(host)
        , m_port(port)
        , m_txFd(-1)
        , m_activeCam(0)
        , m_stop(false)
        , m_front(true)
        , m_switchRequested(false)
        , m_cameraDesired(true)
        , m_txStreamEnabled(enableTxStream)
    {
    }

    void enableTxStream(const QString &host, int port)
    {
        QMutexLocker lock(&m_mu);
        m_host = host;
        m_port = port;
        m_txStreamEnabled = true;
        if (m_activeCam) {
            m_activeCam->wake();
        }
    }

    void requestStop()
    {
        QMutexLocker lock(&m_mu);
        m_stop = true;
        if (m_activeCam) {
            m_activeCam->wake();
        }
        if (m_txFd >= 0) {
            ::shutdown(m_txFd, SHUT_RDWR);
        }
    }

    void requestSwitchCamera()
    {
        QMutexLocker lock(&m_mu);
        m_front = !m_front;
        m_switchRequested = true;
        if (m_activeCam) {
            m_activeCam->wake();
        }
    }

    void setCameraEnabled(bool enabled)
    {
        QMutexLocker lock(&m_mu);
        m_cameraDesired = enabled;
        if (m_activeCam) {
            m_activeCam->wake();
        }
    }

protected:
    void run()
    {
        qDebug() << "[CallVideoTX] worker started";
        int fd = -1;
        bool streamConnected = false;

        {
            NativeCameraCapture cam(m_owner);
            {
                QMutexLocker lock(&m_mu);
                m_activeCam = &cam;
            }
            bool activeFront = m_front;
            QByteArray camBuf;
            unsigned int txFrames = 0;

            while (!m_stop) {
                bool wantEnabled = true;
                bool wantFront = activeFront;
                bool needSwitch = false;
                bool wantStream = false;
                QString txHost;
                int txPort = 0;
                {
                    QMutexLocker lock(&m_mu);
                    wantEnabled = m_cameraDesired;
                    wantStream = m_txStreamEnabled;
                    txHost = m_host;
                    txPort = m_port;
                    if (m_switchRequested) {
                        m_switchRequested = false;
                        wantFront = m_front;
                        needSwitch = (wantFront != activeFront);
                    }
                }

                if (wantStream && !streamConnected) {
                    fd = connectLoopback(txHost, txPort);
                    if (fd < 0) {
                        qWarning() << "[CallVideoTX] connect() failed:" << errno;
                        break;
                    }
                    {
                        QMutexLocker lock(&m_mu);
                        if (m_stop) {
                            ::close(fd);
                            fd = -1;
                            break;
                        }
                        m_txFd = fd;
                    }
                    QByteArray tokHdr;
                    const QByteArray tok = readDaemonToken();
                    if (!tok.isEmpty()) {
                        tokHdr = "X-MessengerX-Token: " + tok + "\r\n";
                    }
                    QByteArray txReq = QString(
                        "POST /call/video/tx HTTP/1.1\r\n"
                        "Host: %1:%2\r\n")
                                           .arg(txHost).arg(txPort).toAscii() +
                                       tokHdr +
                                       "Transfer-Encoding: chunked\r\n"
                                       "Content-Type: application/octet-stream\r\n\r\n";
                    if (!sendExact(fd, txReq.constData(), static_cast<size_t>(txReq.size()), &m_stop)) {
                        qWarning() << "[CallVideoTX] send header failed:" << errno;
                        break;
                    }
                    streamConnected = true;
                    qDebug() << "[CallVideoTX] stream connected, native libcamapi ready";
                }

                if (!wantEnabled) {
                    if (cam.isOpen()) {
                        qDebug() << "[CallVideoTX] Camera disabled";
                        cam.close();
                    }
                    msleep(50);
                    continue;
                }

                if (!cam.isOpen()) {
                    if (!cam.open(wantFront)) {
                        if (!cam.open(!wantFront)) {
                            msleep(200);
                            continue;
                        }
                        activeFront = !wantFront;
                        QMutexLocker lock(&m_mu);
                        m_front = activeFront;
                    } else {
                        activeFront = wantFront;
                    }
                } else if (needSwitch) {
                    qDebug() << "[CallVideoTX] Switching camera front=" << activeFront << "->" << wantFront;
                    cam.close();
                    msleep(60);
                    if (!cam.open(wantFront)) {
                        if (!cam.open(activeFront)) {
                            msleep(200);
                            continue;
                        }
                        QMutexLocker lock(&m_mu);
                        m_front = activeFront;
                    } else {
                        activeFront = wantFront;
                    }
                }

                qint64 ts = 0;
                int isKey = 0;
                int nread = cam.read(camBuf, &ts, &isKey, 50);
                if (nread > 0 && streamConnected) {
                    if (!sendChunkedVideoFrame(fd, camBuf.constData(), nread, &m_stop)) {
                        break;
                    }
                    txFrames++;
                    if (txFrames <= 3 || (txFrames % 100) == 0) {
                        qDebug() << "[CallVideoTX] tx frame=" << txFrames << "bytes=" << nread << "key=" << isKey;
                    }
                }
            }

            {
                QMutexLocker lock(&m_mu);
                m_activeCam = 0;
            }
            cam.close();
            if (streamConnected && !m_stop) {
                volatile bool noStop = false;
                sendExact(fd, "0\r\n\r\n", 5, &noStop);
            }
        }

        {
            QMutexLocker lock(&m_mu);
            if (m_txFd >= 0) {
                ::close(m_txFd);
                m_txFd = -1;
            }
        }
    }

private:
    CallVideoPlayer *m_owner;
    QString m_host;
    int m_port;
    QMutex m_mu;
    int m_txFd;
    NativeCameraCapture *m_activeCam;
    volatile bool m_stop;
    bool m_front;
    bool m_switchRequested;
    bool m_cameraDesired;
    bool m_txStreamEnabled;
};

QMutex *q10VideoLibraryMutex()
{
    return &g_videoDecMu;
}

void *q10VideoLibraryHandle()
{
    QMutexLocker lock(&g_videoDecMu);
    if (!g_videoLibHandle) {
        g_videoLibHandle = dlopen("app/native/lib/libq10video.so", RTLD_NOW);
        if (!g_videoLibHandle) {
            g_videoLibHandle = dlopen("libq10video.so", RTLD_NOW);
        }
    }
    return g_videoLibHandle;
}

CallVideoPlayer::CallVideoPlayer(QObject *parent)
    : QThread(parent)
    , m_host("127.0.0.1")
    , m_port(18080)
    , m_sockFd(-1)
    , m_stop(false)
    , m_displayActive(true)
    , m_waitForKey(false)
    , m_latestW(0)
    , m_latestH(0)
    , m_framePending(false)
    , m_localW(0)
    , m_localH(0)
    , m_localPending(false)
    , m_txWorker(0)
{
}

CallVideoPlayer::~CallVideoPlayer()
{
    stopVideo();
}

void CallVideoPlayer::startPreview()
{
    stopVideo();
    ::signal(SIGPIPE, SIG_IGN);
    {
        QMutexLocker lock(&m_mu);
        m_stop = false;
    }
    {
        QMutexLocker lLock(&m_localMu);
        m_localRgbx.clear();
        m_localW = 0;
        m_localH = 0;
        m_localPending = false;
    }
    m_txWorker = new CameraTxWorker(this, m_host, m_port, false);
    m_txWorker->start(QThread::NormalPriority);
}

void CallVideoPlayer::startVideo(const QString &host, int port)
{
    ::signal(SIGPIPE, SIG_IGN);
    if (m_txWorker && m_txWorker->isRunning()) {
        {
            QMutexLocker lock(&m_mu);
            m_host = host;
            m_port = port;
            m_stop = false;
        }
        {
            QMutexLocker fLock(&m_frameMu);
            m_latestRgbx.clear();
            m_latestW = 0;
            m_latestH = 0;
            m_framePending = false;
        }
        m_txWorker->enableTxStream(host, port);
        if (!isRunning()) {
            start(QThread::LowPriority);
        }
        return;
    }

    stopVideo();
    {
        QMutexLocker lock(&m_mu);
        m_host = host;
        m_port = port;
        m_stop = false;
    }
    {
        QMutexLocker fLock(&m_frameMu);
        m_latestRgbx.clear();
        m_latestW = 0;
        m_latestH = 0;
        m_framePending = false;
    }
    {
        QMutexLocker lLock(&m_localMu);
        m_localRgbx.clear();
        m_localW = 0;
        m_localH = 0;
        m_localPending = false;
    }
    m_txWorker = new CameraTxWorker(this, host, port, true);
    m_txWorker->start(QThread::NormalPriority);
    start(QThread::LowPriority);
}

void CallVideoPlayer::stopVideo()
{
    if (m_txWorker) {
        m_txWorker->requestStop();
    }
    {
        QMutexLocker lock(&m_mu);
        m_stop = true;
        if (m_sockFd >= 0) {
            ::shutdown(m_sockFd, SHUT_RDWR);
        }
    }
    if (isRunning()) {
        wait();
    }
    if (m_txWorker) {
        if (m_txWorker->isRunning()) {
            m_txWorker->wait();
        }
        delete m_txWorker;
        m_txWorker = 0;
    }
    {
        QMutexLocker fLock(&m_frameMu);
        m_latestRgbx.clear();
        m_latestW = 0;
        m_latestH = 0;
        m_framePending = false;
    }
    {
        QMutexLocker lLock(&m_localMu);
        m_localRgbx.clear();
        m_localW = 0;
        m_localH = 0;
        m_localPending = false;
    }
}

void CallVideoPlayer::switchCamera()
{
    if (m_txWorker) {
        m_txWorker->requestSwitchCamera();
    }
}

void CallVideoPlayer::setCameraEnabled(bool enabled)
{
    if (m_txWorker) {
        m_txWorker->setCameraEnabled(enabled);
    }
    if (!enabled) {
        QMutexLocker lLock(&m_localMu);
        m_localRgbx.clear();
        m_localW = 0;
        m_localH = 0;
        m_localPending = false;
    }
}

void CallVideoPlayer::setDisplayActive(bool active)
{
    if (!active) {
        m_displayActive = false;
        m_waitForKey = true;
        QMutexLocker fLock(&m_frameMu);
        m_latestRgbx.clear();
        m_latestW = 0;
        m_latestH = 0;
        m_framePending = false;
    } else {
        m_displayActive = true;
    }
}

static bool hasH264Keyframe(const unsigned char *data, int len)
{
    for (int i = 0; i + 4 < len; ++i) {
        if (data[i] == 0 && data[i + 1] == 0) {
            int hdr = -1;
            if (data[i + 2] == 1) {
                hdr = i + 3;
            } else if (data[i + 2] == 0 && data[i + 3] == 1 && i + 4 < len) {
                hdr = i + 4;
            }
            if (hdr > 0) {
                const int nal = data[hdr] & 0x1F;
                if (nal == 5 || nal == 7) {
                    return true;
                }
                i = hdr;
            }
        }
    }
    return false;
}

void CallVideoPlayer::postLocalFrame(const QByteArray &rgbx, int w, int h)
{
    bool shouldEmit = false;
    {
        QMutexLocker lLock(&m_localMu);
        m_localRgbx = rgbx;
        m_localW = w;
        m_localH = h;
        if (!m_localPending) {
            m_localPending = true;
            shouldEmit = true;
        }
    }
    if (shouldEmit) {
        emit localFrameReady();
    }
}

bool CallVideoPlayer::takeLatestFrame(QByteArray &outRgbx, int &outW, int &outH)
{
    QMutexLocker fLock(&m_frameMu);
    if (!m_framePending || m_latestRgbx.isEmpty() || m_latestW <= 0 || m_latestH <= 0) {
        return false;
    }
    outRgbx = m_latestRgbx;
    m_latestRgbx.clear();
    outW = m_latestW;
    outH = m_latestH;
    m_framePending = false;
    return true;
}

bool CallVideoPlayer::takeLatestLocalFrame(QByteArray &outRgbx, int &outW, int &outH)
{
    QMutexLocker lLock(&m_localMu);
    if (!m_localPending || m_localRgbx.isEmpty() || m_localW <= 0 || m_localH <= 0) {
        return false;
    }
    outRgbx = m_localRgbx;
    m_localRgbx.clear();
    outW = m_localW;
    outH = m_localH;
    m_localPending = false;
    return true;
}

void CallVideoPlayer::run()
{
#ifdef __QNXNTO__
    int curPrio = getprio(0);
    if (curPrio > 2) {
        int targetPrio = curPrio - 4;
        if (targetPrio < 2) {
            targetPrio = 2;
        }
        int rc = setprio(0, targetPrio);
        qDebug() << "[CallVideo] lowered QNX decode prio" << curPrio << "->" << targetPrio << "rc=" << rc;
    }
#endif
    qDebug() << "[CallVideo] rx worker started";
    void *videoLib = safeDlopenVideo();
    if (!videoLib) {
        qWarning() << "[CallVideo] Failed to load libq10video.so:" << dlerror();
        return;
    }
    FnDecOpen fnOpen = reinterpret_cast<FnDecOpen>(dlsym(videoLib, "q10_decoder_open"));
    FnDecClose fnClose = reinterpret_cast<FnDecClose>(dlsym(videoLib, "q10_decoder_close"));
    FnDecFrame fnFrame = reinterpret_cast<FnDecFrame>(dlsym(videoLib, "q10_decoder_frame"));
    if (!fnOpen || !fnClose || !fnFrame) {
        qWarning() << "[CallVideo] Missing q10_decoder symbols";
        safeDlcloseVideo(videoLib);
        return;
    }

    void *dec = safeDecOpen(fnOpen);
    if (!dec) {
        qWarning() << "[CallVideo] q10_decoder_open failed";
        safeDlcloseVideo(videoLib);
        return;
    }

    QString host;
    int port = 0;
    {
        QMutexLocker lock(&m_mu);
        host = m_host;
        port = m_port;
    }

    int fd = connectLoopback(host, port);
    if (fd < 0) {
        qWarning() << "[CallVideo] connect() failed:" << errno;
        safeDecClose(fnClose, dec);
        safeDlcloseVideo(videoLib);
        return;
    }
    {
        QMutexLocker lock(&m_mu);
        if (m_stop) {
            ::close(fd);
            safeDecClose(fnClose, dec);
            safeDlcloseVideo(videoLib);
            return;
        }
        m_sockFd = fd;
    }

    QByteArray tokHdr;
    const QByteArray tok = readDaemonToken();
    if (!tok.isEmpty()) {
        tokHdr = "X-MessengerX-Token: " + tok + "\r\n";
    }
    QByteArray req = QString("GET /call/video/rx HTTP/1.0\r\nHost: %1:%2\r\n")
                         .arg(host).arg(port).toAscii() + tokHdr + "\r\n";
    if (!sendExact(fd, req.constData(), static_cast<size_t>(req.size()), &m_stop)) {
        qWarning() << "[CallVideo] send() failed:" << errno;
        goto cleanup;
    }
    {
        QByteArray hdr;
        if (!readHttpHeader(fd, &hdr, &m_stop)) {
            qWarning() << "[CallVideo] failed reading HTTP response header";
            goto cleanup;
        }
        int lineEnd = hdr.indexOf("\r\n");
        QByteArray statusLine = lineEnd > 0 ? hdr.left(lineEnd) : hdr;
        if (!statusLine.contains(" 200 ")) {
            qWarning() << "[CallVideo] HTTP error:" << statusLine;
            goto cleanup;
        }
        qDebug() << "[CallVideo] stream connected, decoding H.264";
    }

    {
        QByteArray rgbxBuf(kMaxRgbxBytes, 0);
        qint64 lastUiMs = 0;
        unsigned int rxCount = 0;
        unsigned int decCount = 0;
        unsigned int skippedSinceResume = 0;
        unsigned char lenBuf[4];

        while (!m_stop) {
            if (!readExact(fd, reinterpret_cast<char *>(lenBuf), 4, &m_stop)) {
                break;
            }
            uint32_t frameLen = (static_cast<uint32_t>(lenBuf[0]) << 24) |
                                (static_cast<uint32_t>(lenBuf[1]) << 16) |
                                (static_cast<uint32_t>(lenBuf[2]) << 8) |
                                static_cast<uint32_t>(lenBuf[3]);
            if (frameLen == 0 || frameLen > static_cast<uint32_t>(kMaxVideoFrameBytes)) {
                qWarning() << "[CallVideo] invalid frame length:" << frameLen;
                break;
            }
            QByteArray h264(static_cast<int>(frameLen), 0);
            if (!readExact(fd, h264.data(), static_cast<size_t>(frameLen), &m_stop)) {
                break;
            }
            rxCount++;
            if (!m_displayActive) {
                continue;
            }
            if (m_waitForKey) {
                const unsigned char *raw = reinterpret_cast<const unsigned char *>(h264.constData());
                if (hasH264Keyframe(raw, h264.size()) || skippedSinceResume >= 60) {
                    m_waitForKey = false;
                    skippedSinceResume = 0;
                } else {
                    skippedSinceResume++;
                    continue;
                }
            }

            int w = 0;
            int h = 0;
            int nbytes = fnFrame(dec, h264.constData(), h264.size(),
                                 rgbxBuf.data(), kMaxRgbxBytes, &w, &h);
            if (rxCount == 1 || (rxCount % 100) == 0) {
                qDebug() << "[CallVideo] rx h264 frame=" << rxCount << "len=" << frameLen
                         << "decBytes=" << nbytes << "size=" << w << "x" << h;
            }
            if (nbytes > 0 && nbytes <= kMaxRgbxBytes && w > 0 && h > 0 && nbytes == w * h * 4) {
                decCount++;
                if (decCount == 1 || (decCount % 100) == 0) {
                    qDebug() << "[CallVideo] decoded frame=" << decCount << "size=" << w << "x" << h;
                }
                qint64 nowMs = videoMonotonicMs();
                if ((nowMs - lastUiMs) >= 125 || decCount == 1) {
                    lastUiMs = nowMs;
                    bool shouldEmit = false;
                    {
                        QMutexLocker fLock(&m_frameMu);
                        m_latestRgbx = QByteArray(rgbxBuf.constData(), nbytes);
                        m_latestW = w;
                        m_latestH = h;
                        if (!m_framePending) {
                            m_framePending = true;
                            shouldEmit = true;
                        }
                    }
                    if (shouldEmit) {
                        emit frameReady();
                    }
                }
            }
        }
    }

cleanup:
    {
        QMutexLocker lock(&m_mu);
        if (m_sockFd >= 0) {
            ::close(m_sockFd);
            m_sockFd = -1;
        }
    }
    safeDecClose(fnClose, dec);
    safeDlcloseVideo(videoLib);
}
