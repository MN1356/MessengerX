#include "gif_animator.h"
#include "call_video.h"

#include <bb/ImageData>
#include <bb/PixelFormat>
#include <bb/data/JsonDataAccess>
#include <QFile>
#include <QHash>
#include <QMetaObject>
#include <QMutex>
#include <QMutexLocker>
#include <QNetworkRequest>
#include <QStringList>
#include <QThread>
#include <QUrl>
#include <QVariantMap>
#include <QVector>

#include <dlfcn.h>
#include <stdint.h>
#include <cstring>

namespace {

typedef void *(*FnGifDecOpen)();
typedef void (*FnGifDecClose)(void *ctx);
typedef int (*FnGifDecFrame)(void *ctx, const char *h264, int len,
                             char *rgbxOut, int maxOut, int *outW, int *outH);

struct CachedGifData {
    QList<bb::cascades::Image> frames;
    int delayMs;
    int width;
    int height;
};

struct PendingMp4Result {
    QList<QByteArray> rgbxFrames;
    int width;
    int height;
    int delayMs;
};

QString g_gifBaseUrl;
QByteArray g_gifToken;
QNetworkAccessManager *g_gifNam = 0;
QHash<QString, CachedGifData> g_gifCache;
QStringList g_gifOrder;

QMutex g_mp4Mu;
QHash<QString, QList<GifAnimator *> > g_mp4InFlight;
QHash<QString, PendingMp4Result> g_mp4Pending;

QString cleanLocalGifPath(const QString &raw)
{
    QString s = raw.trimmed();
    if (s.startsWith("file://")) {
        s = s.mid(7);
    }
    return s;
}

bool isMp4GifPath(const QString &clean)
{
    const QString lower = clean.toLower();
    return lower.endsWith(".mp4") || lower.endsWith(".m4v") || lower.endsWith(".mov");
}

quint16 readU16(const unsigned char *p)
{
    return static_cast<quint16>((static_cast<quint16>(p[0]) << 8) | static_cast<quint16>(p[1]));
}

quint32 readU32(const unsigned char *p)
{
    return (static_cast<quint32>(p[0]) << 24) |
           (static_cast<quint32>(p[1]) << 16) |
           (static_cast<quint32>(p[2]) << 8) |
           static_cast<quint32>(p[3]);
}

quint64 readU64(const unsigned char *p)
{
    return (static_cast<quint64>(readU32(p)) << 32) | static_cast<quint64>(readU32(p + 4));
}

bool nextBox(const unsigned char *buf, qint64 end, qint64 pos,
             quint32 *typeOut, qint64 *hdrOut, qint64 *sizeOut)
{
    if (pos + 8 > end) {
        return false;
    }
    quint64 sz = readU32(buf + pos);
    quint32 tp = readU32(buf + pos + 4);
    qint64 hdr = 8;
    if (sz == 1) {
        if (pos + 16 > end) {
            return false;
        }
        sz = readU64(buf + pos + 8);
        hdr = 16;
    } else if (sz == 0) {
        sz = static_cast<quint64>(end - pos);
    }
    if (sz < static_cast<quint64>(hdr) || pos + static_cast<qint64>(sz) > end) {
        return false;
    }
    *typeOut = tp;
    *hdrOut = hdr;
    *sizeOut = static_cast<qint64>(sz);
    return true;
}

quint32 fourCC(const char s[4])
{
    return (static_cast<quint32>(static_cast<unsigned char>(s[0])) << 24) |
           (static_cast<quint32>(static_cast<unsigned char>(s[1])) << 16) |
           (static_cast<quint32>(static_cast<unsigned char>(s[2])) << 8) |
           static_cast<quint32>(static_cast<unsigned char>(s[3]));
}

struct Mp4StscEntry {
    quint32 firstChunk;
    quint32 samplesPerChunk;
};

struct Mp4VideoTrack {
    bool valid;
    int nalLenSize;
    quint32 timescale;
    quint64 duration;
    QVector<QByteArray> sps;
    QVector<QByteArray> pps;
    QVector<quint64> sampleOffsets;
    QVector<quint32> sampleSizes;
    int avgSampleDelayMs;
    Mp4VideoTrack()
        : valid(false), nalLenSize(4), timescale(0), duration(0), avgSampleDelayMs(40) {}
};

void parseAvcC(const unsigned char *p, qint64 len, Mp4VideoTrack *tr)
{
    if (len < 7 || p[0] != 1) {
        return;
    }
    tr->nalLenSize = static_cast<int>(p[4] & 0x03) + 1;
    qint64 off = 5;
    int numSps = static_cast<int>(p[off] & 0x1f);
    off += 1;
    for (int i = 0; i < numSps && off + 2 <= len; ++i) {
        int spsLen = static_cast<int>(readU16(p + off));
        off += 2;
        if (spsLen > 0 && off + spsLen <= len) {
            tr->sps.append(QByteArray(reinterpret_cast<const char *>(p + off), spsLen));
        }
        off += spsLen;
    }
    if (off >= len) {
        return;
    }
    int numPps = static_cast<int>(p[off]);
    off += 1;
    for (int i = 0; i < numPps && off + 2 <= len; ++i) {
        int ppsLen = static_cast<int>(readU16(p + off));
        off += 2;
        if (ppsLen > 0 && off + ppsLen <= len) {
            tr->pps.append(QByteArray(reinterpret_cast<const char *>(p + off), ppsLen));
        }
        off += ppsLen;
    }
}

void parseStsd(const unsigned char *buf, qint64 start, qint64 end, Mp4VideoTrack *tr)
{
    if (start + 8 > end) {
        return;
    }
    quint32 count = readU32(buf + start + 4);
    qint64 pos = start + 8;
    const quint32 tAvc1 = fourCC("avc1");
    const quint32 tAvc3 = fourCC("avc3");
    const quint32 tAvcC = fourCC("avcC");
    for (quint32 i = 0; i < count; ++i) {
        quint32 tp = 0;
        qint64 hdr = 0;
        qint64 sz = 0;
        if (!nextBox(buf, end, pos, &tp, &hdr, &sz)) {
            break;
        }
        if (tp == tAvc1 || tp == tAvc3) {
            qint64 sub = pos + hdr + 78; // VisualSampleEntry header is 78 bytes
            while (sub < pos + sz) {
                quint32 stp = 0;
                qint64 shdr = 0;
                qint64 ssz = 0;
                if (!nextBox(buf, pos + sz, sub, &stp, &shdr, &ssz)) {
                    break;
                }
                if (stp == tAvcC) {
                    parseAvcC(buf + sub + shdr, ssz - shdr, tr);
                }
                sub += ssz;
            }
        }
        pos += sz;
    }
}

void parseStbl(const unsigned char *buf, qint64 start, qint64 end, Mp4VideoTrack *tr,
               QVector<quint64> *chunkOffsets, QVector<Mp4StscEntry> *stsc,
               quint32 *sttsCountOut, quint64 *sttsTotalDurOut)
{
    const quint32 tStsd = fourCC("stsd");
    const quint32 tStsz = fourCC("stsz");
    const quint32 tStco = fourCC("stco");
    const quint32 tCo64 = fourCC("co64");
    const quint32 tStsc = fourCC("stsc");
    const quint32 tStts = fourCC("stts");
    qint64 pos = start;
    while (pos < end) {
        quint32 tp = 0;
        qint64 hdr = 0;
        qint64 sz = 0;
        if (!nextBox(buf, end, pos, &tp, &hdr, &sz)) {
            break;
        }
        const unsigned char *p = buf + pos + hdr;
        qint64 plen = sz - hdr;
        if (tp == tStsd) {
            parseStsd(buf, pos + hdr, pos + sz, tr);
        } else if (tp == tStsz && plen >= 12) {
            quint32 defSize = readU32(p + 4);
            quint32 count = readU32(p + 8);
            if (count > 50000) {
                count = 50000;
            }
            tr->sampleSizes.resize(static_cast<int>(count));
            for (quint32 i = 0; i < count; ++i) {
                if (defSize != 0) {
                    tr->sampleSizes[static_cast<int>(i)] = defSize;
                } else if (12 + static_cast<qint64>(i + 1) * 4 <= plen) {
                    tr->sampleSizes[static_cast<int>(i)] = readU32(p + 12 + i * 4);
                } else {
                    tr->sampleSizes[static_cast<int>(i)] = 0;
                }
            }
        } else if (tp == tStco && plen >= 8) {
            quint32 count = readU32(p + 4);
            if (count > 50000) {
                count = 50000;
            }
            chunkOffsets->resize(static_cast<int>(count));
            for (quint32 i = 0; i < count && 8 + static_cast<qint64>(i + 1) * 4 <= plen; ++i) {
                (*chunkOffsets)[static_cast<int>(i)] = readU32(p + 8 + i * 4);
            }
        } else if (tp == tCo64 && plen >= 8) {
            quint32 count = readU32(p + 4);
            if (count > 50000) {
                count = 50000;
            }
            chunkOffsets->resize(static_cast<int>(count));
            for (quint32 i = 0; i < count && 8 + static_cast<qint64>(i + 1) * 8 <= plen; ++i) {
                (*chunkOffsets)[static_cast<int>(i)] = readU64(p + 8 + i * 8);
            }
        } else if (tp == tStsc && plen >= 8) {
            quint32 count = readU32(p + 4);
            if (count > 50000) {
                count = 50000;
            }
            for (quint32 i = 0; i < count && 8 + static_cast<qint64>(i + 1) * 12 <= plen; ++i) {
                Mp4StscEntry e;
                e.firstChunk = readU32(p + 8 + i * 12);
                e.samplesPerChunk = readU32(p + 8 + i * 12 + 4);
                stsc->append(e);
            }
        } else if (tp == tStts && plen >= 8) {
            quint32 count = readU32(p + 4);
            quint32 totalCnt = 0;
            quint64 totalDur = 0;
            for (quint32 i = 0; i < count && 8 + static_cast<qint64>(i + 1) * 8 <= plen; ++i) {
                quint32 sc = readU32(p + 8 + i * 8);
                quint32 sd = readU32(p + 8 + i * 8 + 4);
                totalCnt += sc;
                totalDur += static_cast<quint64>(sc) * static_cast<quint64>(sd);
            }
            *sttsCountOut = totalCnt;
            *sttsTotalDurOut = totalDur;
        }
        pos += sz;
    }
}

void parseTrak(const unsigned char *buf, qint64 start, qint64 end, Mp4VideoTrack *out)
{
    Mp4VideoTrack tr;
    QVector<quint64> chunkOffsets;
    QVector<Mp4StscEntry> stsc;
    quint32 sttsCount = 0;
    quint64 sttsTotalDur = 0;
    bool isVideo = false;

    const quint32 tMdia = fourCC("mdia");
    const quint32 tMdhd = fourCC("mdhd");
    const quint32 tHdlr = fourCC("hdlr");
    const quint32 tMinf = fourCC("minf");
    const quint32 tStbl = fourCC("stbl");
    const quint32 tVide = fourCC("vide");

    qint64 pos = start;
    while (pos < end) {
        quint32 tp = 0;
        qint64 hdr = 0;
        qint64 sz = 0;
        if (!nextBox(buf, end, pos, &tp, &hdr, &sz)) {
            break;
        }
        if (tp == tMdia) {
            qint64 mpos = pos + hdr;
            qint64 mend = pos + sz;
            while (mpos < mend) {
                quint32 mtp = 0;
                qint64 mhdr = 0;
                qint64 msz = 0;
                if (!nextBox(buf, mend, mpos, &mtp, &mhdr, &msz)) {
                    break;
                }
                const unsigned char *mp = buf + mpos + mhdr;
                qint64 mplen = msz - mhdr;
                if (mtp == tMdhd && mplen >= 20) {
                    int ver = mp[0];
                    if (ver == 1 && mplen >= 32) {
                        tr.timescale = readU32(mp + 20);
                        tr.duration = readU64(mp + 24);
                    } else {
                        tr.timescale = readU32(mp + 12);
                        tr.duration = readU32(mp + 16);
                    }
                } else if (mtp == tHdlr && mplen >= 12) {
                    if (readU32(mp + 8) == tVide) {
                        isVideo = true;
                    }
                } else if (mtp == tMinf) {
                    qint64 npos = mpos + mhdr;
                    qint64 nend = mpos + msz;
                    while (npos < nend) {
                        quint32 ntp = 0;
                        qint64 nhdr = 0;
                        qint64 nsz = 0;
                        if (!nextBox(buf, nend, npos, &ntp, &nhdr, &nsz)) {
                            break;
                        }
                        if (ntp == tStbl) {
                            parseStbl(buf, npos + nhdr, npos + nsz, &tr, &chunkOffsets, &stsc, &sttsCount, &sttsTotalDur);
                        }
                        npos += nsz;
                    }
                }
                mpos += msz;
            }
        }
        pos += sz;
    }

    if (!isVideo || tr.sps.isEmpty() || tr.pps.isEmpty() || tr.sampleSizes.isEmpty() || chunkOffsets.isEmpty() || stsc.isEmpty()) {
        return;
    }

    const int numSamples = tr.sampleSizes.size();
    tr.sampleOffsets.reserve(numSamples);
    int sampleIdx = 0;
    for (int ci = 0; ci < chunkOffsets.size() && sampleIdx < numSamples; ++ci) {
        quint32 chunkNum = static_cast<quint32>(ci + 1);
        quint32 spc = stsc[0].samplesPerChunk;
        for (int si = 0; si < stsc.size(); ++si) {
            if (chunkNum >= stsc[si].firstChunk) {
                spc = stsc[si].samplesPerChunk;
            } else {
                break;
            }
        }
        quint64 off = chunkOffsets[ci];
        for (quint32 j = 0; j < spc && sampleIdx < numSamples; ++j) {
            tr.sampleOffsets.append(off);
            off += tr.sampleSizes[sampleIdx];
            sampleIdx++;
        }
    }
    if (tr.sampleOffsets.isEmpty()) {
        return;
    }
    if (tr.timescale > 0 && sttsCount > 0 && sttsTotalDur > 0) {
        double avgMs = (static_cast<double>(sttsTotalDur) * 1000.0) /
                       (static_cast<double>(sttsCount) * static_cast<double>(tr.timescale));
        if (avgMs >= 10.0 && avgMs <= 500.0) {
            tr.avgSampleDelayMs = static_cast<int>(avgMs + 0.5);
        }
    }
    tr.valid = true;
    *out = tr;
}

Mp4VideoTrack parseMp4VideoTrack(const QByteArray &data)
{
    Mp4VideoTrack out;
    const unsigned char *buf = reinterpret_cast<const unsigned char *>(data.constData());
    const qint64 end = data.size();
    const quint32 tMoov = fourCC("moov");
    const quint32 tTrak = fourCC("trak");
    qint64 pos = 0;
    while (pos < end) {
        quint32 tp = 0;
        qint64 hdr = 0;
        qint64 sz = 0;
        if (!nextBox(buf, end, pos, &tp, &hdr, &sz)) {
            break;
        }
        if (tp == tMoov) {
            qint64 mpos = pos + hdr;
            qint64 mend = pos + sz;
            while (mpos < mend) {
                quint32 mtp = 0;
                qint64 mhdr = 0;
                qint64 msz = 0;
                if (!nextBox(buf, mend, mpos, &mtp, &mhdr, &msz)) {
                    break;
                }
                if (mtp == tTrak) {
                    parseTrak(buf, mpos + mhdr, mpos + msz, &out);
                    if (out.valid) {
                        return out;
                    }
                }
                mpos += msz;
            }
        }
        pos += sz;
    }
    return out;
}

QByteArray avccToAnnexB(const unsigned char *src, int len, const Mp4VideoTrack &tr, bool forceParamSets)
{
    static const char kStartCode[4] = { 0, 0, 0, 1 };
    QByteArray out;
    out.reserve(len + 64);

    bool needParams = forceParamSets;
    if (!needParams) {
        int pos = 0;
        while (pos + tr.nalLenSize <= len) {
            quint32 nlen = 0;
            for (int k = 0; k < tr.nalLenSize; ++k) {
                nlen = (nlen << 8) | src[pos + k];
            }
            pos += tr.nalLenSize;
            if (nlen == 0 || pos + static_cast<qint64>(nlen) > len) {
                break;
            }
            if ((src[pos] & 0x1f) == 5) {
                needParams = true;
                break;
            }
            pos += static_cast<int>(nlen);
        }
    }

    if (needParams) {
        for (int i = 0; i < tr.sps.size(); ++i) {
            out.append(kStartCode, 4);
            out.append(tr.sps[i]);
        }
        for (int i = 0; i < tr.pps.size(); ++i) {
            out.append(kStartCode, 4);
            out.append(tr.pps[i]);
        }
    }

    int pos = 0;
    while (pos + tr.nalLenSize <= len) {
        quint32 nlen = 0;
        for (int k = 0; k < tr.nalLenSize; ++k) {
            nlen = (nlen << 8) | src[pos + k];
        }
        pos += tr.nalLenSize;
        if (nlen == 0 || pos + static_cast<qint64>(nlen) > len) {
            break;
        }
        out.append(kStartCode, 4);
        out.append(reinterpret_cast<const char *>(src + pos), static_cast<int>(nlen));
        pos += static_cast<int>(nlen);
    }
    return out;
}

QByteArray downscaleRgbx(const char *src, int sw, int sh, int maxEdge, int *outW, int *outH)
{
    int dw = sw;
    int dh = sh;
    if (dw > maxEdge || dh > maxEdge) {
        if (dw >= dh) {
            dh = (dh * maxEdge) / dw;
            dw = maxEdge;
        } else {
            dw = (dw * maxEdge) / dh;
            dh = maxEdge;
        }
    }
    if (dw < 1) dw = 1;
    if (dh < 1) dh = 1;
    *outW = dw;
    *outH = dh;
    if (dw == sw && dh == sh) {
        return QByteArray(src, sw * sh * 4);
    }
    QByteArray out(dw * dh * 4, 0);
    const quint32 *sp = reinterpret_cast<const quint32 *>(src);
    quint32 *dp = reinterpret_cast<quint32 *>(out.data());
    for (int y = 0; y < dh; ++y) {
        int sy = (y * sh) / dh;
        const quint32 *srow = sp + sy * sw;
        quint32 *drow = dp + y * dw;
        for (int x = 0; x < dw; ++x) {
            int sx = (x * sw) / dw;
            drow[x] = srow[sx];
        }
    }
    return out;
}

class Mp4GifWorker : public QThread
{
public:
    explicit Mp4GifWorker(const QString &key) : m_key(key) {}

protected:
    virtual void run()
    {
        PendingMp4Result res;
        res.width = 0;
        res.height = 0;
        res.delayMs = 100;

        QFile f(m_key);
        if (f.open(QIODevice::ReadOnly) && f.size() > 0 && f.size() <= 12 * 1024 * 1024) {
            QByteArray data = f.readAll();
            f.close();
            Mp4VideoTrack tr = parseMp4VideoTrack(data);
            if (tr.valid) {
                void *lib = q10VideoLibraryHandle();
                if (lib) {
                    FnGifDecOpen fnOpen = reinterpret_cast<FnGifDecOpen>(dlsym(lib, "q10_decoder_open"));
                    FnGifDecClose fnClose = reinterpret_cast<FnGifDecClose>(dlsym(lib, "q10_decoder_close"));
                    FnGifDecFrame fnFrame = reinterpret_cast<FnGifDecFrame>(dlsym(lib, "q10_decoder_frame"));
                    void *dec = 0;
                    if (fnOpen && fnClose && fnFrame) {
                        QMutexLocker decLock(q10VideoLibraryMutex());
                        dec = fnOpen();
                    }
                    if (dec) {
                        const int maxRgbx = 1280 * 720 * 4;
                        QByteArray rgbx(maxRgbx, 0);
                        int total = tr.sampleOffsets.size();
                        if (total > 120) {
                            total = 120;
                        }
                        const int maxKeep = 18;
                        int step = (total > maxKeep) ? ((total + maxKeep - 1) / maxKeep) : 1;
                        const unsigned char *base = reinterpret_cast<const unsigned char *>(data.constData());
                        const quint64 dataLen = static_cast<quint64>(data.size());
                        int decodedCount = 0;
                        for (int i = 0; i < total; ++i) {
                            const quint64 off = tr.sampleOffsets[i];
                            const quint32 sz = tr.sampleSizes[i];
                            if (sz == 0 || off > dataLen || static_cast<quint64>(sz) > dataLen - off) {
                                continue;
                            }
                            QByteArray annex = avccToAnnexB(base + off, static_cast<int>(sz), tr, i == 0);
                            if (annex.isEmpty()) {
                                continue;
                            }
                            int outW = 0;
                            int outH = 0;
                            int rc = fnFrame(dec, annex.constData(), annex.size(),
                                             rgbx.data(), maxRgbx, &outW, &outH);
                            if (rc > 0 && outW > 0 && outH > 0 && outW <= 1280 && outH <= 720) {
                                if ((decodedCount % step) == 0 && res.rgbxFrames.size() < maxKeep) {
                                    int dw = 0;
                                    int dh = 0;
                                    QByteArray scaled = downscaleRgbx(rgbx.constData(), outW, outH, 260, &dw, &dh);
                                    if (res.width == 0) {
                                        res.width = dw;
                                        res.height = dh;
                                    }
                                    if (dw == res.width && dh == res.height) {
                                        res.rgbxFrames.append(scaled);
                                    }
                                }
                                decodedCount++;
                            }
                        }
                        int dms = tr.avgSampleDelayMs * step;
                        if (dms < 60) dms = 60;
                        if (dms > 200) dms = 200;
                        res.delayMs = dms;
                        {
                            QMutexLocker decLock(q10VideoLibraryMutex());
                            fnClose(dec);
                        }
                    }
                }
            }
        }

        QMutexLocker lock(&g_mp4Mu);
        QList<GifAnimator *> targets = g_mp4InFlight.take(m_key);
        if (!res.rgbxFrames.isEmpty() && !targets.isEmpty()) {
            g_mp4Pending.insert(m_key, res);
        }
        for (int i = 0; i < targets.size(); ++i) {
            QMetaObject::invokeMethod(targets.at(i), "onMp4Ready", Qt::QueuedConnection, Q_ARG(QString, m_key));
        }
    }

private:
    QString m_key;
};

} // namespace

GifAnimator::GifAnimator(QObject *parent)
    : QObject(parent)
    , m_active(false)
    , m_hasAnimation(false)
    , m_frameWidth(0)
    , m_frameHeight(0)
    , m_index(0)
    , m_delayMs(100)
    , m_timer(new QTimer(this))
    , m_reply(0)
{
    connect(m_timer, SIGNAL(timeout()), this, SLOT(onTick()));
}

GifAnimator::~GifAnimator()
{
    {
        QMutexLocker lock(&g_mp4Mu);
        QHash<QString, QList<GifAnimator *> >::iterator it = g_mp4InFlight.begin();
        while (it != g_mp4InFlight.end()) {
            it.value().removeAll(this);
            ++it;
        }
    }
    m_timer->stop();
    if (m_reply) {
        QNetworkReply *old = m_reply;
        m_reply = 0;
        old->disconnect(this);
        old->abort();
        old->deleteLater();
    }
}

void GifAnimator::configure(const QString &baseUrl, const QByteArray &token)
{
    g_gifBaseUrl = baseUrl.trimmed();
    g_gifToken = token;
}

void GifAnimator::clearCache()
{
    g_gifCache.clear();
    g_gifOrder.clear();
    QMutexLocker lock(&g_mp4Mu);
    g_mp4Pending.clear();
}

QString GifAnimator::source() const { return m_source; }
bool GifAnimator::active() const { return m_active; }
bool GifAnimator::hasAnimation() const { return m_hasAnimation; }
int GifAnimator::frameWidth() const { return m_frameWidth; }
int GifAnimator::frameHeight() const { return m_frameHeight; }

bb::cascades::Image GifAnimator::frame() const
{
    if (m_frames.isEmpty()) {
        return bb::cascades::Image();
    }
    int idx = m_index;
    if (idx < 0 || idx >= m_frames.size()) {
        idx = 0;
    }
    return m_frames.at(idx);
}

void GifAnimator::setSource(const QString &src)
{
    if (m_source == src) {
        return;
    }
    m_source = src;
    emit sourceChanged();
    resetAnimation();
    loadIfNeeded();
}

void GifAnimator::setActive(bool on)
{
    if (m_active == on) {
        return;
    }
    m_active = on;
    emit activeChanged();
    if (!m_active) {
        m_timer->stop();
        return;
    }
    if (!m_frames.isEmpty()) {
        if (m_frames.size() > 1) {
            m_timer->start(m_delayMs);
        }
    } else {
        loadIfNeeded();
    }
}

void GifAnimator::resetAnimation()
{
    {
        QMutexLocker lock(&g_mp4Mu);
        QHash<QString, QList<GifAnimator *> >::iterator it = g_mp4InFlight.begin();
        while (it != g_mp4InFlight.end()) {
            it.value().removeAll(this);
            ++it;
        }
    }
    m_timer->stop();
    if (m_reply) {
        QNetworkReply *old = m_reply;
        m_reply = 0;
        old->disconnect(this);
        old->abort();
        old->deleteLater();
    }
    m_frames.clear();
    m_frameWidth = 0;
    m_frameHeight = 0;
    m_index = 0;
    if (m_hasAnimation) {
        m_hasAnimation = false;
        emit hasAnimationChanged();
        emit frameChanged();
    }
}

void GifAnimator::loadIfNeeded()
{
    if (!m_active) {
        return;
    }
    const QString clean = cleanLocalGifPath(m_source);
    const bool isGif = clean.toLower().endsWith(".gif");
    const bool isMp4 = isMp4GifPath(clean);
    if (!isGif && !isMp4) {
        return;
    }
    if (g_gifCache.contains(clean)) {
        const CachedGifData &cached = g_gifCache[clean];
        startFromFrames(cached.frames, cached.delayMs, cached.width, cached.height);
        return;
    }
    if (isMp4) {
        bool startWorker = false;
        {
            QMutexLocker lock(&g_mp4Mu);
            if (!g_mp4InFlight.contains(clean)) {
                g_mp4InFlight.insert(clean, QList<GifAnimator *>());
                startWorker = true;
            }
            if (!g_mp4InFlight[clean].contains(this)) {
                g_mp4InFlight[clean].append(this);
            }
        }
        if (startWorker) {
            Mp4GifWorker *worker = new Mp4GifWorker(clean);
            QObject::connect(worker, SIGNAL(finished()), worker, SLOT(deleteLater()));
            worker->start();
        }
        return;
    }
    if (g_gifBaseUrl.isEmpty() || m_reply) {
        return;
    }
    if (!g_gifNam) {
        g_gifNam = new QNetworkAccessManager();
    }
    const QString urlStr = g_gifBaseUrl + "/gif-frames?path="
        + QString::fromUtf8(QUrl::toPercentEncoding(clean));
    QNetworkRequest req((QUrl(urlStr)));
    if (!g_gifToken.isEmpty()) {
        req.setRawHeader("X-MessengerX-Token", g_gifToken);
    }
    m_reply = g_gifNam->get(req);
    m_reply->setProperty("gif_key", clean);
    connect(m_reply, SIGNAL(finished()), this, SLOT(onFramesFinished()));
}

void GifAnimator::onFramesFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    const bool isCurrent = (reply == m_reply);
    if (isCurrent) {
        m_reply = 0;
    }
    const QString key = reply->property("gif_key").toString();
    const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    const QByteArray payload = reply->readAll();
    reply->deleteLater();
    if (!isCurrent || status != 200 || payload.isEmpty()) {
        return;
    }
    bb::data::JsonDataAccess jda;
    QVariant parsed = jda.loadFromBuffer(payload);
    if (jda.hasError() || parsed.type() != QVariant::Map) {
        return;
    }
    const QVariantMap m = parsed.toMap();
    if (!m.value("animated").toBool()) {
        return;
    }
    const QVariantList rawFrames = m.value("frames").toList();
    QList<bb::cascades::Image> imgs;
    for (int i = 0; i < rawFrames.size(); ++i) {
        const QString fp = rawFrames.at(i).toString().trimmed();
        if (!fp.isEmpty()) {
            imgs.append(bb::cascades::Image(QUrl::fromLocalFile(fp)));
        }
    }
    if (imgs.size() <= 1) {
        return;
    }
    int delayMs = m.value("delay_ms").toInt();
    if (delayMs < 60) {
        delayMs = 60;
    } else if (delayMs > 300) {
        delayMs = 300;
    }
    if (!g_gifCache.contains(key)) {
        if (g_gifOrder.size() >= 24) {
            g_gifCache.remove(g_gifOrder.takeFirst());
        }
        g_gifOrder.append(key);
    }
    CachedGifData entry;
    entry.frames = imgs;
    entry.delayMs = delayMs;
    entry.width = 0;
    entry.height = 0;
    g_gifCache.insert(key, entry);

    if (cleanLocalGifPath(m_source) == key) {
        startFromFrames(imgs, delayMs, 0, 0);
    }
}

void GifAnimator::onMp4Ready(const QString &key)
{
    if (!g_gifCache.contains(key)) {
        PendingMp4Result pending;
        bool hasPending = false;
        {
            QMutexLocker lock(&g_mp4Mu);
            if (g_mp4Pending.contains(key)) {
                pending = g_mp4Pending.take(key);
                hasPending = true;
            }
        }
        if (hasPending && !pending.rgbxFrames.isEmpty() && pending.width > 0 && pending.height > 0) {
            const int rowBytes = pending.width * 4;
            QList<bb::cascades::Image> imgs;
            for (int i = 0; i < pending.rgbxFrames.size(); ++i) {
                const QByteArray &rgbx = pending.rgbxFrames.at(i);
                if (rgbx.size() != rowBytes * pending.height) {
                    continue;
                }
                bb::ImageData imgData(bb::PixelFormat::RGBX, pending.width, pending.height);
                unsigned char *dst = imgData.pixels();
                const int stride = imgData.bytesPerLine();
                const char *src = rgbx.constData();
                for (int y = 0; y < pending.height; ++y) {
                    std::memcpy(dst + y * stride, src + y * rowBytes, static_cast<size_t>(rowBytes));
                }
                imgs.append(bb::cascades::Image(imgData));
            }
            if (!imgs.isEmpty()) {
                if (g_gifOrder.size() >= 24) {
                    g_gifCache.remove(g_gifOrder.takeFirst());
                }
                g_gifOrder.append(key);
                CachedGifData entry;
                entry.frames = imgs;
                entry.delayMs = pending.delayMs;
                entry.width = pending.width;
                entry.height = pending.height;
                g_gifCache.insert(key, entry);
            }
        }
    }
    if (cleanLocalGifPath(m_source) == key && g_gifCache.contains(key)) {
        const CachedGifData &cached = g_gifCache[key];
        startFromFrames(cached.frames, cached.delayMs, cached.width, cached.height);
    }
}

void GifAnimator::startFromFrames(const QList<bb::cascades::Image> &frames, int delayMs, int w, int h)
{
    if (frames.isEmpty()) {
        return;
    }
    m_frames = frames;
    m_frameWidth = w;
    m_frameHeight = h;
    m_delayMs = delayMs;
    m_index = 0;
    if (!m_hasAnimation) {
        m_hasAnimation = true;
        emit hasAnimationChanged();
    }
    emit frameChanged();
    if (m_active && m_frames.size() > 1) {
        m_timer->start(m_delayMs);
    }
}

void GifAnimator::onTick()
{
    if (!m_active || m_frames.size() <= 1) {
        m_timer->stop();
        return;
    }
    m_index = (m_index + 1) % m_frames.size();
    emit frameChanged();
}
