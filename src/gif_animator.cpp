#include "gif_animator.h"

#include <bb/data/JsonDataAccess>
#include <QHash>
#include <QNetworkRequest>
#include <QStringList>
#include <QUrl>
#include <QVariantMap>

namespace {

struct CachedGifData {
    QList<bb::cascades::Image> frames;
    int delayMs;
};

QString g_gifBaseUrl;
QByteArray g_gifToken;
QNetworkAccessManager *g_gifNam = 0;
QHash<QString, CachedGifData> g_gifCache;
QStringList g_gifOrder;

QString cleanLocalGifPath(const QString &raw)
{
    QString s = raw.trimmed();
    if (s.startsWith("file://")) {
        s = s.mid(7);
    }
    return s;
}

} // namespace

GifAnimator::GifAnimator(QObject *parent)
    : QObject(parent)
    , m_active(false)
    , m_hasAnimation(false)
    , m_index(0)
    , m_delayMs(100)
    , m_timer(new QTimer(this))
    , m_reply(0)
{
    connect(m_timer, SIGNAL(timeout()), this, SLOT(onTick()));
}

GifAnimator::~GifAnimator()
{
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

QString GifAnimator::source() const { return m_source; }
bool GifAnimator::active() const { return m_active; }
bool GifAnimator::hasAnimation() const { return m_hasAnimation; }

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
        m_timer->start(m_delayMs);
    } else {
        loadIfNeeded();
    }
}

void GifAnimator::resetAnimation()
{
    m_timer->stop();
    if (m_reply) {
        QNetworkReply *old = m_reply;
        m_reply = 0;
        old->disconnect(this);
        old->abort();
        old->deleteLater();
    }
    m_frames.clear();
    m_index = 0;
    if (m_hasAnimation) {
        m_hasAnimation = false;
        emit hasAnimationChanged();
        emit frameChanged();
    }
}

void GifAnimator::loadIfNeeded()
{
    if (!m_active || g_gifBaseUrl.isEmpty()) {
        return;
    }
    const QString clean = cleanLocalGifPath(m_source);
    if (!clean.toLower().endsWith(".gif")) {
        return;
    }
    if (g_gifCache.contains(clean)) {
        const CachedGifData &cached = g_gifCache[clean];
        startFromFrames(cached.frames, cached.delayMs);
        return;
    }
    if (m_reply) {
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
    g_gifCache.insert(key, entry);

    if (cleanLocalGifPath(m_source) == key) {
        startFromFrames(imgs, delayMs);
    }
}

void GifAnimator::startFromFrames(const QList<bb::cascades::Image> &frames, int delayMs)
{
    if (frames.size() <= 1) {
        return;
    }
    m_frames = frames;
    m_delayMs = delayMs;
    m_index = 0;
    if (!m_hasAnimation) {
        m_hasAnimation = true;
        emit hasAnimationChanged();
    }
    emit frameChanged();
    if (m_active) {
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
