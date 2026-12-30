#include "headless_service.h"
#include "i18n.h"

#include <bb/data/JsonDataAccess>
#include <bb/platform/Notification>
#include <bb/platform/NotificationApplicationSettings>
#include <bb/platform/NotificationGlobalSettings>
#include <bb/platform/NotificationMode>
#include <bb/platform/NotificationPolicy>
#include <bb/platform/NotificationType>
#include <bb/system/InvokeTargetReply>
#include <bps/led.h>
#include <bps/navigator.h>
#include <bps/vibration.h>
#include <QByteArray>
#include <QCoreApplication>
#include <QDateTime>
#include <QDebug>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QLatin1String>
#include <QNetworkRequest>
#include <QProcessEnvironment>
#include <QSettings>
#include <QSet>
#include <QStringList>
#include <QUrl>

#include <cstring>
#include <fcntl.h>
#include <sys/resource.h>
#include <time.h>
#include <unistd.h>

using namespace bb::data;

static const char *kIncomingCallNotifKey = "incoming_call";
static void invalidateHeadlessAuthToken();

static QString trHeadless(const QString &key)
{
    static QString s_cachedLang;
    static QVariantMap s_cachedMap;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.sync();
    const QString lang = settings.value("ui/language", "en").toString();
    if (lang != s_cachedLang || s_cachedMap.isEmpty()) {
        s_cachedLang = lang;
        s_cachedMap = buildI18nMap(lang);
    }
    const QString val = s_cachedMap.value(key).toString();
    return val.isEmpty() ? key : val;
}

static void clearIncomingCallSystemNotification()
{
    const QString key = QString::fromLatin1(kIncomingCallNotifKey);
    bb::platform::Notification::clearEffects(key);
    bb::platform::Notification::deleteFromInbox(key);
    const QString legacyKey = QLatin1String("messenger10-incoming-call");
    bb::platform::Notification::clearEffects(legacyKey);
    bb::platform::Notification::deleteFromInbox(legacyKey);
}

static QString firstExistingPath(const QStringList &candidates)
{
    foreach (const QString &candidate, candidates) {
        if (QFileInfo(candidate).exists()) {
            return candidate;
        }
    }
    return candidates.isEmpty() ? QString() : candidates.first();
}

static QString notifKeyForThread(const QString &threadId)
{
    QString key = "msg_";
    for (int i = 0; i < threadId.length(); ++i) {
        const QChar ch = threadId.at(i);
        if (ch.isLetterOrNumber() || ch == QLatin1Char('_')) {
            key.append(ch);
        } else {
            key.append(QLatin1Char('_'));
        }
    }
    return key;
}

HeadlessService::HeadlessService(QObject *parent)
    : QObject(parent)
    , m_daemon(new QProcess(this))
    , m_nam(new QNetworkAccessManager(this))
    , m_netConfig(new QNetworkConfigurationManager(this))
    , m_healthTimer(new QTimer(this))
    , m_restartTimer(new QTimer(this))
    , m_netReconnectTimer(new QTimer(this))
    , m_ringVibrateTimer(new QTimer(this))
    , m_hmemWatchTimer(new QTimer(this))
    , m_lockCallPollTimer(new QTimer(this))
    , m_ledWatchTimer(new QTimer(this))
    , m_callLedTimer(new QTimer(this))
    , m_notifDeliverTimer(new QTimer(this))
    , m_eventsReply(0)
    , m_hub(new HubIntegration(this))
    , m_callAudio(new CallAudioPlayer(this))
    , m_invoke(new bb::system::InvokeManager(this))
    , m_homeScreen(new bb::platform::HomeScreen(this))
    , m_notifGlobalSettings(new bb::platform::NotificationGlobalSettings(this))
    , m_notifAppSettings(new bb::platform::NotificationApplicationSettings(this))
    , m_callNotifDialog(0)
    , m_callNotifAcceptBtn(0)
    , m_callNotifDeclineBtn(0)
    , m_shuttingDown(false)
    , m_daemonReady(false)
    , m_polling(false)
    , m_primed(false)
    , m_ringing(false)
    , m_inLockCallDialog(false)
    , m_lockOverlayActive(false)
    , m_pendingVideoOpen(false)
    , m_lockMuted(false)
    , m_lockSpeaker(false)
    , m_msgLedActive(false)
    , m_callLedActive(false)
    , m_msgLedLastBurstMs(0)
    , m_lockConnectedTs(0)
    , m_healthInFlight(false)
    , m_restartBackoffMs(3000)
    , m_videoUnlockTicks(0)
    , m_videoLaunchRetries(0)
    , m_capMiB(30)
    , m_hmemTicks(0)
    , m_hmemRootSeenTicks(0)
    , m_msgLedCycles(0)
    , m_sinceSeq(0)
    , m_baseUrl("http://127.0.0.1:18080")
{
    connect(m_daemon, SIGNAL(readyReadStandardOutput()), this, SLOT(onDaemonOutput()));
    connect(m_daemon, SIGNAL(readyReadStandardError()), this, SLOT(onDaemonOutput()));
    connect(m_daemon, SIGNAL(error(QProcess::ProcessError)), this, SLOT(onDaemonError(QProcess::ProcessError)));
    connect(m_daemon, SIGNAL(finished(int, QProcess::ExitStatus)), this, SLOT(onDaemonFinished(int, QProcess::ExitStatus)));

    m_healthTimer->setInterval(500);
    connect(m_healthTimer, SIGNAL(timeout()), this, SLOT(probeHealth()));

    m_restartTimer->setSingleShot(true);
    m_restartTimer->setInterval(3000);
    connect(m_restartTimer, SIGNAL(timeout()), this, SLOT(restartDaemonLater()));

    m_netReconnectTimer->setSingleShot(true);
    m_netReconnectTimer->setInterval(1500);
    connect(m_netReconnectTimer, SIGNAL(timeout()), this, SLOT(sendNetworkReconnect()));

    m_ringVibrateTimer->setInterval(2000);
    connect(m_ringVibrateTimer, SIGNAL(timeout()), this, SLOT(onRingVibrateTick()));

    m_hmemWatchTimer->setInterval(5000);
    connect(m_hmemWatchTimer, SIGNAL(timeout()), this, SLOT(onHmemWatchTick()));

    m_lockCallPollTimer->setInterval(150);
    connect(m_lockCallPollTimer, SIGNAL(timeout()), this, SLOT(onLockCallActionPoll()));

    m_ledWatchTimer->setInterval(2000);
    connect(m_ledWatchTimer, SIGNAL(timeout()), this, SLOT(onLedWatchTick()));
    m_callLedTimer->setInterval(1500);
    connect(m_callLedTimer, SIGNAL(timeout()), this, SLOT(onCallLedTick()));
    m_notifDeliverTimer->setInterval(80);
    connect(m_notifDeliverTimer, SIGNAL(timeout()), this, SLOT(onNotifDeliverTick()));
    led_cancel("m10_msg");
    led_cancel("m10_call");

    connect(m_netConfig, SIGNAL(onlineStateChanged(bool)), this, SLOT(onNetworkChanged()));
    connect(m_netConfig, SIGNAL(configurationChanged(const QNetworkConfiguration &)),
            this, SLOT(onNetworkConfigChanged(const QNetworkConfiguration &)));
    {
        const QNetworkConfiguration defCfg = m_netConfig->defaultConfiguration();
        if (defCfg.isValid() && (defCfg.state() & QNetworkConfiguration::Active) != 0) {
            m_lastActiveNetId = defCfg.identifier();
        }
    }

    connect(m_invoke, SIGNAL(invoked(const bb::system::InvokeRequest &)),
            this, SLOT(onInvoked(const bb::system::InvokeRequest &)));
    connect(m_homeScreen, SIGNAL(lockStateChanged(bb::platform::DeviceLockState::Type)),
            this, SLOT(onDeviceLockStateChanged(bb::platform::DeviceLockState::Type)));
    connect(m_notifGlobalSettings, SIGNAL(modeChanged(bb::platform::NotificationMode::Type)),
            this, SLOT(onNotificationProfileChanged()));
    connect(m_notifGlobalSettings, SIGNAL(ledChanged(bb::platform::NotificationPolicy::Type)),
            this, SLOT(onNotificationProfileChanged()));
    connect(m_notifGlobalSettings, SIGNAL(soundChanged(bb::platform::NotificationPolicy::Type)),
            this, SLOT(onNotificationProfileChanged()));
    connect(m_notifAppSettings, SIGNAL(alertsEnabledChanged(bool)),
            this, SLOT(onNotificationProfileChanged()));
    connect(m_notifAppSettings, SIGNAL(ledChanged(bb::platform::NotificationPolicy::Type)),
            this, SLOT(onNotificationProfileChanged()));

    m_hub->init();
    startDaemon();
    m_healthTimer->start();
}

HeadlessService::~HeadlessService()
{
    shutdown();
}

void HeadlessService::shutdown()
{
    if (m_shuttingDown) {
        return;
    }
    m_shuttingDown = true;
    m_healthTimer->stop();
    m_restartTimer->stop();
    m_netReconnectTimer->stop();
    m_ringVibrateTimer->stop();
    m_hmemWatchTimer->stop();
    m_notifDeliverTimer->stop();
    for (int i = 0; i < m_pendingNotifs.size(); ++i) {
        const PendingMessageNotif &it = m_pendingNotifs.at(i);
        deliverMessageNotification(it.threadId, it.title, it.body, it.ts, it.traceSeq);
    }
    m_pendingNotifs.clear();
    m_ledWatchTimer->stop();
    m_callLedTimer->stop();
    clearMessageLed();
    clearCallLed();
    m_pendingVideoOpen = false;
    m_videoUnlockTicks = 0;
    m_videoLaunchRetries = 0;
    stopLockCallOverlay(QLatin1String("ended"));
    if (m_callAudio) {
        m_callAudio->stopPlayback();
    }
    vibration_request(VIBRATION_INTENSITY_HIGH, 0);
    dismissIncomingCallDialog();
    if (m_eventsReply) {
        m_eventsReply->abort();
        m_eventsReply = 0;
    }
    if (m_daemon && m_daemon->state() != QProcess::NotRunning) {
        m_daemon->terminate();
        if (!m_daemon->waitForFinished(1500)) {
            m_daemon->kill();
            m_daemon->waitForFinished(500);
        }
    }
}

void HeadlessService::startDaemon()
{
    if (m_shuttingDown || m_daemon->state() != QProcess::NotRunning) {
        return;
    }
    const QString appDir = QCoreApplication::applicationDirPath();
    const QString curDir = QDir::currentPath();

    m_daemonExePath = firstExistingPath(QStringList()
        << (appDir + "/messenger-daemon")
        << (curDir + "/app/native/messenger-daemon")
        << QString("app/native/messenger-daemon"));

    const QString certPath = firstExistingPath(QStringList()
        << (appDir + "/assets/cacert.pem")
        << (curDir + "/app/native/assets/cacert.pem")
        << QString("app/native/assets/cacert.pem"));

    const QFileInfo exeInfo(m_daemonExePath);
    qDebug() << "Starting daemon:" << m_daemonExePath
             << "exists=" << exeInfo.exists()
             << "exec=" << exeInfo.isExecutable();

    int capMiB = 30;
    struct rlimit rl;
    if (::getrlimit(RLIMIT_DATA, &rl) == 0 && rl.rlim_cur != RLIM_INFINITY && rl.rlim_cur > 0) {
        capMiB = (int)(rl.rlim_cur / (1024 * 1024));
    }
    m_capMiB = capMiB;
    {
        QFile rf(QDir::homePath() + "/headless_rlimit_mib.txt");
        if (rf.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
            rf.write(QByteArray::number(capMiB));
            rf.close();
        }
    }
    if (capMiB < 64 && QFile::exists("/var/addons/headless-mem/init/start.sh") && !m_hmemWatchTimer->isActive()) {
        m_hmemWatchTimer->start();
    }
    const int goLimitMiB = qMax(16, (capMiB * 2) / 3);

    QProcessEnvironment env = QProcessEnvironment::systemEnvironment();
    env.insert("SSL_CERT_FILE", certPath);
    env.insert("GOMEMLIMIT", QString("%1MiB").arg(goLimitMiB));
    env.insert("GOGC", "25");
    qDebug() << "Headless RLIMIT_DATA=" << capMiB << "MiB, GOMEMLIMIT=" << goLimitMiB << "MiB";
    m_daemon->setProcessEnvironment(env);

    QStringList args;
    args << "-addr" << "127.0.0.1:18080" << "-data" << (QDir::homePath() + "/messenger-data");
    m_daemon->setProcessChannelMode(QProcess::MergedChannels);
    invalidateHeadlessAuthToken();
    m_daemon->start(m_daemonExePath, args);
}

void HeadlessService::restartDaemonLater()
{
    if (m_shuttingDown || m_daemonReady) {
        return;
    }
    startDaemon();
    if (!m_healthTimer->isActive()) {
        m_healthTimer->start();
    }
}

void HeadlessService::onHmemWatchTick()
{
    if (m_shuttingDown || m_capMiB >= 64) {
        m_hmemWatchTimer->stop();
        return;
    }
    struct timespec ts;
    qint64 uptimeSec = 0;
    if (::clock_gettime(CLOCK_MONOTONIC, &ts) == 0) {
        uptimeSec = (qint64)ts.tv_sec;
    }
    const qint64 bootEpoch = (QDateTime::currentMSecsSinceEpoch() / 1000) - uptimeSec;
    const QString markerPath = QDir::homePath() + "/hmem_boot_retry.txt";
    {
        QFile mf(markerPath);
        if (mf.open(QIODevice::ReadOnly)) {
            const qint64 prevBoot = QString::fromUtf8(mf.readAll()).trimmed().toLongLong();
            mf.close();
            if (prevBoot > 0 && qAbs(bootEpoch - prevBoot) <= 30) {
                m_hmemWatchTimer->stop();
                return;
            }
        }
    }
    ++m_hmemTicks;
    if (m_hmemTicks > 36) {
        m_hmemWatchTimer->stop();
        return;
    }
    const bool rootUp = QFile::exists("/base/bin/__root") || QFile::exists("/base/bin/u_root");
    if (!rootUp) {
        return;
    }
    ++m_hmemRootSeenTicks;
    bool hmemLogged = false;
    {
        QFile lf("/var/log/installer.log");
        if (lf.open(QIODevice::ReadOnly)) {
            const QByteArray raw = lf.readAll();
            lf.close();
            if (raw.contains("[HMEM]")) {
                hmemLogged = true;
            }
        }
    }
    // Wait until start.sh logged [HMEM] (if readable) or >= 2 ticks (~10s) after AutoRoot came up.
    if (!hmemLogged && m_hmemRootSeenTicks < 2) {
        return;
    }
    if (m_ringing) {
        return;
    }
    {
        QFile mf(markerPath);
        if (mf.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
            mf.write(QByteArray::number(bootEpoch));
            mf.close();
        }
    }
    m_hmemWatchTimer->stop();
    qDebug() << "[HMEM] AutoRoot ready while RLIMIT_DATA=" << m_capMiB << "MiB -> restarting headless for 128 MiB";
    shutdown();
    ::_exit(1);
}

void HeadlessService::onDaemonOutput()
{
    if (!m_daemon) {
        return;
    }
    const QByteArray out = m_daemon->readAllStandardOutput();
    if (!out.isEmpty()) {
        qDebug() << "[daemon]" << QString::fromUtf8(out).trimmed();
    }
}

void HeadlessService::onDaemonError(QProcess::ProcessError err)
{
    qWarning() << "Daemon process error:" << err << m_daemon->errorString() << m_daemonExePath;
}

void HeadlessService::onDaemonFinished(int exitCode, QProcess::ExitStatus exitStatus)
{
    if (m_shuttingDown) {
        return;
    }
    qWarning() << "Daemon exited unexpectedly:" << exitCode << exitStatus;
    m_daemonReady = false;
    m_ringing = false;
    clearCallLed();
    dismissIncomingCallDialog();
    m_restartTimer->start(m_restartBackoffMs);
    m_restartBackoffMs = qMin(m_restartBackoffMs * 2, 60000);
}

void HeadlessService::onNetworkChanged()
{
    if (!m_shuttingDown && m_daemonReady && m_netConfig && m_netConfig->isOnline()) {
        m_netReconnectTimer->start();
    }
}

void HeadlessService::onNetworkConfigChanged(const QNetworkConfiguration &cfg)
{
    if (m_shuttingDown || !m_daemonReady || !cfg.isValid()) {
        return;
    }
    if ((cfg.state() & QNetworkConfiguration::Active) == 0) {
        return;
    }
    const QString id = cfg.identifier();
    if (id.isEmpty()) {
        return;
    }
    if (m_lastActiveNetId.isEmpty()) {
        m_lastActiveNetId = id;
        return;
    }
    if (id != m_lastActiveNetId) {
        qDebug() << "[Net] active interface changed:" << m_lastActiveNetId << "->" << id << cfg.name();
        m_lastActiveNetId = id;
        m_netReconnectTimer->start();
    }
}

void HeadlessService::sendNetworkReconnect()
{
    if (!m_shuttingDown && m_daemonReady && m_netConfig && m_netConfig->isOnline()) {
        qDebug() << "[Net] network changed -> POST /reconnect";
        QNetworkReply *reply = postJson("/reconnect", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

static QString extractHubThreadId(const bb::system::InvokeRequest &req)
{
    const QString raw = QString::fromUtf8(req.data()).trimmed();
    if (raw.startsWith(QLatin1Char('{'))) {
        JsonDataAccess jda;
        const QVariantMap root = jda.loadFromBuffer(req.data()).toMap();
        const QVariantMap attrs = root.value("attributes").toMap();
        QString tid = attrs.value("sourceId").toString().trimmed();
        if (tid.isEmpty()) {
            tid = attrs.value("messageid").toString().trimmed();
        }
        return tid;
    }
    return raw;
}

void HeadlessService::onInvoked(const bb::system::InvokeRequest &req)
{
    const QString action = req.action();
    qDebug() << "Headless invoked action=" << action << "mime=" << req.mimeType() << "uri=" << req.uri();
    if (action == QLatin1String(HubIntegration::ACTION_MARK_READ)) {
        const QString tid = extractHubThreadId(req);
        if (!tid.isEmpty()) {
            if (m_msgLedThreadId.isEmpty() || tid == m_msgLedThreadId) {
                clearMessageLed();
            }
            if (m_hub) {
                m_hub->markThreadRead(tid);
            }
            const QString nkey = notifKeyForThread(tid);
            bb::platform::Notification::clearEffects(nkey);
            bb::platform::Notification::deleteFromInbox(nkey);
            if (m_daemonReady) {
                QNetworkReply *reply = postJson("/threads/" + tid + "/read", QVariantMap());
                connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
            }
        }
        return;
    }
    if (action == QLatin1String(HubIntegration::ACTION_MARK_UNREAD)) {
        const QString tid = extractHubThreadId(req);
        if (!tid.isEmpty() && m_hub) {
            m_hub->markThreadUnread(tid);
        }
        return;
    }
    if (action == QLatin1String(HubIntegration::ACTION_DELETE)) {
        const QString tid = extractHubThreadId(req);
        if (!tid.isEmpty()) {
            if (m_msgLedThreadId.isEmpty() || tid == m_msgLedThreadId) {
                clearMessageLed();
            }
            if (m_hub) {
                m_hub->removeThreadItem(tid);
            }
        }
        return;
    }
    if (!m_shuttingDown && !m_daemonReady && m_daemon->state() == QProcess::NotRunning) {
        startDaemon();
        if (!m_healthTimer->isActive()) {
            m_healthTimer->start();
        }
    }
}

bool HeadlessService::isUiForeground() const
{
    const QByteArray path = (QDir::homePath() + "/ui_fg.lock").toLocal8Bit();
    int fd = ::open(path.constData(), O_RDONLY);
    if (fd < 0) {
        return false;
    }
    struct flock fl;
    std::memset(&fl, 0, sizeof(fl));
    fl.l_type = F_WRLCK;
    fl.l_whence = SEEK_SET;
    fl.l_start = 0;
    fl.l_len = 0;
    bool locked = false;
    if (::fcntl(fd, F_GETLK, &fl) == 0 && fl.l_type != F_UNLCK) {
        locked = true;
    }
    ::close(fd);
    return locked;
}

bool HeadlessService::isUiAlive() const
{
    const QByteArray path = (QDir::homePath() + "/ui_alive.lock").toLocal8Bit();
    int fd = ::open(path.constData(), O_RDONLY);
    if (fd < 0) {
        return false;
    }
    struct flock fl;
    std::memset(&fl, 0, sizeof(fl));
    fl.l_type = F_WRLCK;
    fl.l_whence = SEEK_SET;
    fl.l_start = 0;
    fl.l_len = 0;
    bool locked = false;
    if (::fcntl(fd, F_GETLK, &fl) == 0 && fl.l_type != F_UNLCK) {
        locked = true;
    }
    ::close(fd);
    return locked;
}

static QByteArray g_headlessDaemonToken;

static void invalidateHeadlessAuthToken()
{
    g_headlessDaemonToken.clear();
}

static QByteArray readDaemonAuthToken()
{
    if (!g_headlessDaemonToken.isEmpty()) {
        return g_headlessDaemonToken;
    }
    QFile f(QDir::homePath() + "/messenger-data/api.token");
    if (!f.open(QIODevice::ReadOnly)) {
        return QByteArray();
    }
    g_headlessDaemonToken = f.readAll().trimmed();
    return g_headlessDaemonToken;
}

QNetworkReply *HeadlessService::getRequest(const QString &path)
{
    QNetworkRequest req(QUrl(m_baseUrl + path));
    const QByteArray tok = readDaemonAuthToken();
    if (!tok.isEmpty()) {
        req.setRawHeader("X-MessengerX-Token", tok);
    }
    return m_nam->get(req);
}

QNetworkReply *HeadlessService::postJson(const QString &path, const QVariantMap &payload)
{
    QNetworkRequest req(QUrl(m_baseUrl + path));
    req.setHeader(QNetworkRequest::ContentTypeHeader, "application/json");
    const QByteArray tok = readDaemonAuthToken();
    if (!tok.isEmpty()) {
        req.setRawHeader("X-MessengerX-Token", tok);
    }
    QByteArray body = "{}";
    if (!payload.isEmpty()) {
        JsonDataAccess jda;
        body.clear();
        jda.saveToBuffer(payload, &body);
    }
    return m_nam->post(req, body);
}

QVariant HeadlessService::parseJsonReply(QNetworkReply *reply, QString *errorOut) const
{
    if (!reply) {
        if (errorOut) {
            *errorOut = "null reply";
        }
        return QVariant();
    }
    const QByteArray data = reply->readAll();
    if (reply->error() != QNetworkReply::NoError && data.isEmpty()) {
        if (errorOut) {
            *errorOut = reply->errorString();
        }
        return QVariant();
    }
    JsonDataAccess jda;
    QVariant v = jda.loadFromBuffer(data);
    if (jda.hasError()) {
        if (errorOut) {
            *errorOut = reply->error() != QNetworkReply::NoError ? reply->errorString() : QString("invalid JSON");
        }
        return QVariant();
    }
    if (reply->error() != QNetworkReply::NoError) {
        if (errorOut) {
            *errorOut = reply->errorString();
        }
        return QVariant();
    }
    return v;
}

void HeadlessService::probeHealth()
{
    if (m_shuttingDown || m_healthInFlight) {
        return;
    }
    m_healthInFlight = true;
    QNetworkReply *reply = getRequest("/health");
    connect(reply, SIGNAL(finished()), this, SLOT(onHealthFinished()));
}

void HeadlessService::onHealthFinished()
{
    m_healthInFlight = false;
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        return;
    }

    const bool wasReady = m_daemonReady;
    m_daemonReady = true;
    m_restartBackoffMs = 3000;
    m_healthTimer->stop();
    m_restartTimer->stop();

    if (!wasReady) {
        qDebug() << "Daemon /health ready";
    }
    if (!m_polling) {
        pollEvents();
    }
}

void HeadlessService::pollEvents()
{
    if (m_shuttingDown || !m_daemonReady || m_polling) {
        return;
    }
    m_polling = true;
    QString path = QString("/events?since=%1&timeout=25&consumer=headless").arg(m_sinceSeq);
    if (!m_eventStreamId.isEmpty())
        path += QString("&stream=") + m_eventStreamId;
    m_eventsReply = getRequest(path);
    connect(m_eventsReply, SIGNAL(finished()), this, SLOT(onEventsFinished()));
}

void HeadlessService::onEventsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    if (m_eventsReply == reply) {
        m_eventsReply = 0;
    }
    reply->deleteLater();
    m_polling = false;

    if (m_shuttingDown) {
        return;
    }

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (m_daemon->state() == QProcess::NotRunning && !m_restartTimer->isActive()) {
            m_daemonReady = false;
            m_restartTimer->start();
            return;
        }
        QTimer::singleShot(1500, this, SLOT(pollEvents()));
        return;
    }

    const bool wasPrimed = m_primed;
    m_primed = true;

    const QVariantMap payload = v.toMap();
    m_eventStreamId = payload.value("stream").toString();
    const qulonglong seq = payload.value("seq").toULongLong();
    const bool traceSync = payload.value("sync_trace").toBool();
    if (traceSync) {
        qDebug() << "[SYNC_TRACE] headless poll since=" << m_sinceSeq << "seq=" << seq
                 << "primed=" << wasPrimed << "events=" << payload.value("events").toList().size();
    }
    if (seq != m_sinceSeq) {
        m_sinceSeq = seq;
    }

    bool pendingRinging = false;
    QString pendingCallerName;
    QString pendingCallType;
    QString pendingAvatarPath;
    QString pendingConference;

    const QVariantList evts = payload.value("events").toList();
    for (int i = 0; i < evts.size(); ++i) {
        const QVariantMap ev = evts.at(i).toMap();
        const QString type = ev.value("type").toString();
        if (type == "resync") {
            qDebug() << "[Events] resync received seq=" << seq;
            continue;
        } else if (type == "thread_update" && ev.contains("thread")) {
            const QVariantMap th = ev.value("thread").toMap();
            const QString tid = QString::number(th.value("id").toLongLong());
            const QString tname = th.value("name").toString().trimmed();
            if (!tid.isEmpty() && !HubIntegration::isPlaceholderTitle(tname)) {
                m_threadNames.insert(tid, tname);
                if (m_hub) {
                    m_hub->updateThreadTitle(tid, tname);
                }
            }
            if (m_msgLedActive && !m_msgLedThreadId.isEmpty() && tid == m_msgLedThreadId && th.value("unread_count").toInt() == 0) {
                clearMessageLed();
            }
        } else if (type == "message" && ev.contains("message")) {
            const QVariantMap msg = ev.value("message").toMap();
            const qulonglong traceSeq = traceSync ? ev.value("seq").toULongLong() : 0;
            const bool foreground = !msg.value("is_self").toBool() && isUiForeground();
            if (traceSync) {
                qDebug() << "[SYNC_TRACE] headless decision seq=" << traceSeq
                         << "primed=" << wasPrimed << "self=" << msg.value("is_self").toBool()
                         << "foreground=" << foreground << "notify=" << ev.value("notify").toBool();
            }
            const QString tid = QString::number(msg.value("thread_id").toLongLong());
            if (msg.value("is_self").toBool()) {
                if (ev.value("notify").toBool() && m_msgLedActive && !m_msgLedThreadId.isEmpty() && tid == m_msgLedThreadId) {
                    clearMessageLed();
                }
                continue;
            }
            if (foreground || !ev.value("notify").toBool()) {
                continue;
            }
            QVariantMap claim;
            claim.insert("thread_id", tid);
            claim.insert("message_id", msg.value("id"));
            QNetworkReply *notification = postJson(QString("/events/%1/claim-notification").arg(ev.value("seq").toULongLong()), claim);
            notification->setProperty("notification_message", msg);
            notification->setProperty("notification_trace_seq", traceSeq);
            connect(notification, SIGNAL(finished()), this, SLOT(onNotificationClaimFinished()));
        } else if (type == "call" && ev.contains("call")) {
            const QVariantMap c = ev.value("call").toMap();
            const QString st = c.value("state").toString();
            const QString conf = c.value("conference_name").toString();
            const QString callerNick = c.value("caller_nickname").toString().trimmed();
            const bool showNick = QSettings("Nhatu3rn", "Messenger10").value("ui/showNicknames", true).toBool();
            QString caller = (showNick && !callerNick.isEmpty()) ? callerNick : c.value("caller_name").toString().trimmed();
            if (caller.isEmpty()) {
                caller = c.value("caller_id").toString().trimmed();
            }
            const QString callerAvatar = c.value("caller_avatar_path").toString().trimmed();
            QString ctype = c.value("call_type").toString().trimmed();
            if (ctype.isEmpty()) {
                ctype = "voice";
            }
            qDebug() << "[Call] event state=" << st << "conf=" << conf
                     << "caller=" << caller << "type=" << ctype
                     << "uiFg=" << isUiForeground();
            if (st == "ringing") {
                m_ringing = true;
                pendingRinging = true;
                pendingCallerName = caller;
                pendingCallType = ctype;
                pendingAvatarPath = callerAvatar;
                pendingConference = conf;
                if (m_lockOverlayActive && m_ringingConference == conf) {
                    bool metaChanged = false;
                    if (!caller.isEmpty() && caller != m_ringingCallerName) {
                        m_ringingCallerName = caller;
                        metaChanged = true;
                    }
                    if (!callerAvatar.isEmpty() && callerAvatar != m_ringingAvatarPath) {
                        m_ringingAvatarPath = callerAvatar;
                        metaChanged = true;
                    }
                    if (metaChanged) {
                        writeLockCallState(QLatin1String("ringing"), m_ringingCallerName, m_ringingCallType);
                    }
                }
            } else if (st == "connected") {
                m_ringing = false;
                pendingRinging = false;
                m_ringVibrateTimer->stop();
                vibration_request(VIBRATION_INTENSITY_HIGH, 0);
                clearCallLed();
                clearIncomingCallSystemNotification();
                if (m_lockOverlayActive) {
                    if (m_lockConnectedTs <= 0) {
                        m_lockConnectedTs = QDateTime::currentMSecsSinceEpoch() / 1000;
                    }
                    writeLockCallState(QLatin1String("connected"), m_ringingCallerName, m_ringingCallType);
                } else if (!m_inLockCallDialog) {
                    dismissIncomingCallDialog();
                }
                if ((m_lockOverlayActive || m_inLockCallDialog) && !isUiAlive() && m_callAudio && !m_callAudio->isCallAudioRunning()) {
                    const bool isPassport = QSettings("Nhatu3rn", "Messenger10").value("device/is_passport", false).toBool();
                    m_callAudio->setPassportHeadroom(isPassport);
                    m_callAudio->setMuted(m_lockMuted);
                    m_callAudio->setAudioRoute(m_lockSpeaker ? CallAudioPlayer::RouteSpeaker : CallAudioPlayer::RouteAuto);
                    m_callAudio->startPlayback("127.0.0.1", 18080);
                    if (m_lockCallPollTimer && !m_lockCallPollTimer->isActive()) {
                        m_lockCallPollTimer->start();
                    }
                    qDebug() << "[LockCall] started headless CallAudioPlayer";
                }
            } else if (st == "dismissed" || st == "ended") {
                const bool wasMissed = m_ringing && !isUiForeground();
                m_ringing = false;
                pendingRinging = false;
                m_pendingVideoOpen = false;
                m_videoUnlockTicks = 0;
                m_videoLaunchRetries = 0;
                clearCallLed();
                if (wasMissed) {
                    triggerMessageLed();
                }
                if (m_callAudio) {
                    m_callAudio->stopPlayback();
                }
                stopLockCallOverlay(st);
                dismissIncomingCallDialog();
                clearIncomingCallSystemNotification();
            }
        }
    }

    if (pendingRinging && (!isUiForeground() || !isDeviceUnlocked())) {
        const bool isNewRing = ((!m_callNotifDialog && !m_lockOverlayActive) || m_ringingConference != pendingConference);
        if (isNewRing) {
            if (pendingCallType != "video" && hasRootLockOverlay()) {
                launchLockCallOverlay(pendingCallerName, pendingCallType, pendingAvatarPath);
            } else {
                showIncomingCallDialog(pendingCallerName, pendingCallType);
            }
            onRingVibrateTick();
            triggerCallLed();
            if (!m_ringVibrateTimer->isActive()) {
                m_ringVibrateTimer->start();
            }
        }
        m_ringingConference = pendingConference;

        bb::system::InvokeRequest callReq;
        callReq.setTarget("com.NhatLee.MessengerX");
        callReq.setAction("bb.action.OPEN");
        callReq.setMimeType("text/plain");
        callReq.setData(QByteArray("call_open"));

        const QString callTitle = pendingCallType == "video" ? trHeadless("incomingVideoCall") : trHeadless("incomingVoiceCall");
        const QString callBody = pendingCallerName.isEmpty() ? trHeadless("messengerCall") : pendingCallerName;
        if (m_hub) {
            m_hub->upsertThreadItem(QLatin1String("call_open"), callTitle, callBody, QDateTime::currentMSecsSinceEpoch(), false);
        }

        bb::platform::NotificationGlobalSettings gs;
        bb::platform::NotificationApplicationSettings appNotif;
        const bool soundAllowed = appNotif.alertsEnabled() &&
                                  gs.mode() != bb::platform::NotificationMode::Silent &&
                                  gs.mode() != bb::platform::NotificationMode::Vibrate &&
                                  gs.sound() != bb::platform::NotificationPolicy::Deny &&
                                  appNotif.sound() != bb::platform::NotificationPolicy::Deny;
        const QString ringPath = HubIntegration::publicAssetPath() + QLatin1String("ringtone.wav");
        bb::platform::Notification notif(QString::fromLatin1(kIncomingCallNotifKey));
        notif.setType(bb::platform::NotificationType::HubOff);
        notif.setIconUrl(QUrl::fromLocalFile(HubIntegration::publicAssetPath() + QLatin1String("ic_hub_in_unread_logo.png")));
        notif.setTitle(callTitle);
        notif.setBody(callBody);
        if (soundAllowed && QFile::exists(ringPath)) {
            notif.setSoundUrl(QUrl::fromLocalFile(ringPath));
        }
        notif.setInvokeRequest(callReq);
        notif.notify();

        if (isNewRing && m_invoke && (pendingCallType == "video" || !isUiAlive())) {
            bb::system::InvokeTargetReply *invReply = m_invoke->invoke(callReq);
            if (invReply) {
                connect(invReply, SIGNAL(finished()), invReply, SLOT(deleteLater()));
            }
        }
    }

    QTimer::singleShot(50, this, SLOT(pollEvents()));
}

void HeadlessService::onNotificationClaimFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply)
        return;
    reply->deleteLater();
    if (m_shuttingDown || !parseJsonReply(reply, 0).toMap().value("claimed").toBool())
        return;
    const QVariantMap msg = reply->property("notification_message").toMap();
    const QString tid = QString::number(msg.value("thread_id").toLongLong());
    postMessageNotification(tid, msg, reply->property("notification_trace_seq").toULongLong());
}

void HeadlessService::postMessageNotification(const QString &threadId, const QVariantMap &msg, qulonglong traceSeq)
{
    if (threadId.isEmpty()) {
        return;
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.sync();
    const QSet<QString> muted = QSet<QString>::fromList(settings.value("ui/mutedThreads").toStringList());
    if (muted.contains(threadId)) {
        if (traceSeq) qDebug() << "[SYNC_TRACE] muted seq=" << traceSeq;
        return;
    }

    QString sender = msg.value("sender_name").toString().trimmed();
    QString title = m_threadNames.value(threadId).trimmed();
    if (HubIntegration::isPlaceholderTitle(sender)) {
        sender.clear();
    }
    if (HubIntegration::isPlaceholderTitle(title)) {
        title.clear();
    }
    if (title.isEmpty()) {
        title = sender.isEmpty() ? QString("MessengerX") : sender;
    } else if (!sender.isEmpty() && sender != title) {
        title = sender + " in " + title;
    }

    const QString body = HubIntegration::formatNotificationBody(msg);

    const qint64 ts = msg.value("timestamp_ms").toLongLong();
    triggerMessageLed(threadId);
    if (!isDeviceUnlocked() && isDisplayOff() && wakeScreenForNotification()) {
        // BB10 LockscreenNotification.cpp ignores UDS notifications arriving while
        // the LCD is still off. Wake the display first and submit UDS once lit
        // (with a 1.1s hard ceiling so a notification is never dropped).
        PendingMessageNotif item;
        item.threadId = threadId;
        item.title = title;
        item.body = body;
        item.ts = ts;
        item.traceSeq = traceSeq;
        item.queuedMs = QDateTime::currentMSecsSinceEpoch();
        item.litMs = 0;
        m_pendingNotifs.append(item);
        if (!m_notifDeliverTimer->isActive()) {
            m_notifDeliverTimer->start();
        }
        return;
    }
    deliverMessageNotification(threadId, title, body, ts, traceSeq);
}

void HeadlessService::deliverMessageNotification(const QString &threadId, const QString &title, const QString &body, qint64 ts, qulonglong traceSeq)
{
    const bool hubOk = (m_hub && m_hub->upsertThreadItem(threadId, title, body, ts, true));
    if (!hubOk) {
        qWarning() << "[Hub] upsertThreadItem failed for" << threadId << "- falling back to system Notification";
        bb::system::InvokeRequest req;
        req.setTarget("com.NhatLee.MessengerX");
        req.setAction("bb.action.OPEN");
        req.setMimeType("text/plain");
        req.setData(threadId.toUtf8());

        bb::platform::Notification notif(notifKeyForThread(threadId));
        notif.setTitle(title);
        notif.setBody(body);
        notif.setInvokeRequest(req);
        notif.notify();
    }
    if (traceSeq) qDebug() << "[SYNC_TRACE] notification requested seq=" << traceSeq << "hub_ok=" << hubOk;
}

void HeadlessService::onNotifDeliverTick()
{
    if (m_shuttingDown || m_pendingNotifs.isEmpty()) {
        m_notifDeliverTimer->stop();
        return;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    const bool lit = !isDisplayOff();
    int delivered = 0;
    while (delivered < m_pendingNotifs.size()) {
        PendingMessageNotif &item = m_pendingNotifs[delivered];
        if (lit && item.litMs == 0) {
            item.litMs = nowMs;
        }
        const bool ready = (item.litMs > 0 && (nowMs - item.litMs) >= 160)
                        || (nowMs - item.queuedMs) >= 1100;
        if (!ready) {
            break;
        }
        const PendingMessageNotif copy = item;
        m_pendingNotifs.removeAt(delivered);
        deliverMessageNotification(copy.threadId, copy.title, copy.body, copy.ts, copy.traceSeq);
    }
    if (m_pendingNotifs.isEmpty()) {
        m_notifDeliverTimer->stop();
    }
}

bool HeadlessService::isDisplayOff() const
{
    QFile bklt(QLatin1String("/pps/services/backlight/display0/state"));
    if (bklt.open(QIODevice::ReadOnly)) {
        const QByteArray raw = bklt.readAll();
        bklt.close();
        const int idx = raw.indexOf("CurrentBrightness:n:");
        if (idx >= 0) {
            const int valStart = idx + 20;
            int valEnd = raw.indexOf('\n', valStart);
            if (valEnd < 0) valEnd = raw.size();
            bool ok = false;
            const double val = raw.mid(valStart, valEnd - valStart).trimmed().toDouble(&ok);
            if (ok) {
                return val <= 0.5;
            }
        }
    }
    QFile nav(QLatin1String("/pps/services/navigator/state"));
    if (nav.open(QIODevice::ReadOnly)) {
        const QByteArray raw = nav.readAll();
        nav.close();
        const int idx = raw.indexOf("idleMode::");
        if (idx >= 0) {
            const int valStart = idx + 10;
            int valEnd = raw.indexOf('\n', valStart);
            if (valEnd < 0) valEnd = raw.size();
            const QByteArray val = raw.mid(valStart, valEnd - valStart).trimmed();
            if (!val.isEmpty()) {
                return val != "not idle";
            }
        }
    }
    return false;
}

static bool isLedAllowed()
{
    bb::platform::NotificationGlobalSettings gs;
    bb::platform::NotificationApplicationSettings appNotif;
    if (!appNotif.alertsEnabled()) {
        return false;
    }
    if (gs.mode() == bb::platform::NotificationMode::AlertsOff) {
        return false;
    }
    if (gs.led() == bb::platform::NotificationPolicy::Deny ||
        appNotif.led() == bb::platform::NotificationPolicy::Deny) {
        return false;
    }
    return true;
}

void HeadlessService::triggerMessageLed(const QString &threadId)
{
    if (!isLedAllowed() || isDeviceUnlocked() || isUiForeground()) {
        return;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    m_msgLedActive = true;
    m_msgLedThreadId = threadId;
    if (!m_callLedActive) {
        led_cancel("m10_msg");
        led_request_rgb("m10_msg", 0x00FF0000, 3);
        m_msgLedLastBurstMs = nowMs;
        m_msgLedCycles = 1;
    } else {
        m_msgLedLastBurstMs = 0;
        m_msgLedCycles = 0;
    }
    if (!m_ledWatchTimer->isActive()) {
        m_ledWatchTimer->start();
    }
}

void HeadlessService::clearMessageLed()
{
    if (m_msgLedActive) {
        led_cancel("m10_msg");
        m_msgLedActive = false;
    }
    m_msgLedLastBurstMs = 0;
    m_msgLedCycles = 0;
    m_msgLedThreadId.clear();
    m_ledWatchTimer->stop();
}

void HeadlessService::triggerCallLed()
{
    if (!isLedAllowed()) {
        return;
    }
    // Pause any overlapping message burst while ringing.
    led_cancel("m10_msg");
    m_callLedActive = true;
    led_cancel("m10_call");
    led_request_rgb("m10_call", 0x0000FF00, 1);
    if (!m_callLedTimer->isActive()) {
        m_callLedTimer->start();
    }
}

void HeadlessService::onCallLedTick()
{
    if (!m_callLedActive || !m_ringing || !isLedAllowed()) {
        clearCallLed();
        return;
    }
    led_cancel("m10_call");
    led_request_rgb("m10_call", 0x0000FF00, 1);
}

void HeadlessService::clearCallLed()
{
    m_callLedTimer->stop();
    if (m_callLedActive) {
        led_cancel("m10_call");
        m_callLedActive = false;
    }
}

void HeadlessService::onLedWatchTick()
{
    if (!m_msgLedActive) {
        m_ledWatchTimer->stop();
        return;
    }
    if (isDeviceUnlocked() || isUiForeground()) {
        clearMessageLed();
        return;
    }
    if (!isLedAllowed()) {
        clearMessageLed();
        return;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    static const int kMaxCycles = 5;
    static const qint64 kDelayMs = 25000LL;
    if (m_msgLedCycles >= kMaxCycles) {
        if ((nowMs - m_msgLedLastBurstMs) >= 5000LL) {
            clearMessageLed();
        }
        return;
    }
    if (!m_callLedActive && (nowMs - m_msgLedLastBurstMs) >= kDelayMs) {
        led_cancel("m10_msg");
        led_request_rgb("m10_msg", 0x00FF0000, 3);
        m_msgLedLastBurstMs = nowMs;
        ++m_msgLedCycles;
    }
}

bool HeadlessService::wakeScreenForNotification()
{
    bb::platform::NotificationGlobalSettings gs;
    bb::platform::NotificationApplicationSettings appNotif;
    if (!appNotif.alertsEnabled() || gs.mode() == bb::platform::NotificationMode::AlertsOff) {
        return false;
    }
    if (isDeviceUnlocked()) {
        return false;
    }
    const QString helper = QFile::exists("/base/bin/__root") ? QString("/base/bin/__root")
                         : (QFile::exists("/base/bin/u_root") ? QString("/base/bin/u_root") : QString());
    if (helper.isEmpty()) {
        return false;
    }
    QProcess *proc = new QProcess(this);
    connect(proc, SIGNAL(started()), this, SLOT(onWakeProcessStarted()));
    connect(proc, SIGNAL(finished(int,QProcess::ExitStatus)), proc, SLOT(deleteLater()));
    connect(proc, SIGNAL(error(QProcess::ProcessError)), this, SLOT(onWakeProcessError(QProcess::ProcessError)));
    QProcessEnvironment env;
    env.insert("PATH", "/proc/boot:/bin:/usr/bin:/sbin:/usr/sbin:/base/bin");
    env.insert("HOME", "/root");
    proc->setProcessEnvironment(env);
    QTimer::singleShot(3000, proc, SLOT(kill()));
    proc->start(helper, QStringList());
    return true;
}

void HeadlessService::onWakeProcessStarted()
{
    QProcess *proc = qobject_cast<QProcess *>(sender());
    if (!proc) {
        return;
    }
    proc->write("print \"msg::wakeupDevice\" >/pps/system/navigator/control\n");
    proc->closeWriteChannel();
}

void HeadlessService::onWakeProcessError(QProcess::ProcessError err)
{
    Q_UNUSED(err);
    QProcess *proc = qobject_cast<QProcess *>(sender());
    if (!proc) {
        return;
    }
    if (proc->state() != QProcess::NotRunning) {
        proc->kill();
    }
    proc->deleteLater();
}

void HeadlessService::onRingVibrateTick()
{
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.sync();
    const bool vibratePref = settings.value("call/vibrateOnRing", true).toBool();
    bb::platform::NotificationApplicationSettings appNotif;
    if (m_ringing && !isUiForeground() && vibratePref && appNotif.alertsEnabled()) {
        vibration_request(VIBRATION_INTENSITY_HIGH, 700);
    } else {
        m_ringVibrateTimer->stop();
        vibration_request(VIBRATION_INTENSITY_HIGH, 0);
    }
}

void HeadlessService::dismissIncomingCallDialog()
{
    m_ringVibrateTimer->stop();
    vibration_request(VIBRATION_INTENSITY_HIGH, 0);
    clearCallLed();
    m_ringingConference.clear();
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

void HeadlessService::showIncomingCallDialog(const QString &callerName, const QString &callType)
{
    dismissIncomingCallDialog();
    m_ringingCallerName = callerName;
    m_ringingCallType = callType;
    m_inLockCallDialog = false;
    m_callNotifDialog = new bb::platform::NotificationDialog(this);
    m_callNotifDialog->setTitle((callType == "video"
        ? trHeadless("incomingVideoCall")
        : trHeadless("incomingVoiceCall")) + QString(" \u2014 MessengerX"));
    m_callNotifDialog->setBody(callerName.isEmpty() ? trHeadless("messengerCall") : callerName);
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

    m_callNotifAcceptBtn = new bb::system::SystemUiButton(trHeadless("answer"));
    m_callNotifDeclineBtn = new bb::system::SystemUiButton(trHeadless("decline"));

    const bool answerOnLock = (callType != "video" && isUiAlive());
    if (answerOnLock) {
        m_callNotifDialog->appendButton(m_callNotifAcceptBtn);
    } else {
        bb::system::InvokeRequest acceptReq;
        acceptReq.setTarget("com.NhatLee.MessengerX");
        acceptReq.setAction("bb.action.OPEN");
        acceptReq.setMimeType("text/plain");
        acceptReq.setData(QByteArray("call_accept"));
        m_callNotifDialog->appendButton(m_callNotifAcceptBtn, acceptReq);
    }
    m_callNotifDialog->appendButton(m_callNotifDeclineBtn);

    connect(m_callNotifDialog, SIGNAL(finished(bb::platform::NotificationResult::Type)),
            this, SLOT(onIncomingCallDialogFinished(bb::platform::NotificationResult::Type)));
    m_callNotifDialog->show();
}

void HeadlessService::showActiveLockCallDialog(const QString &callerName)
{
    dismissIncomingCallDialog();
    m_inLockCallDialog = true;
    m_callNotifDialog = new bb::platform::NotificationDialog(this);
    m_callNotifDialog->setTitle(trHeadless("inCallTitle"));
    m_callNotifDialog->setBody(callerName.isEmpty() ? trHeadless("messengerCall") : callerName);
    m_callNotifDialog->setRepeat(false);

    m_callNotifAcceptBtn = 0;
    m_callNotifDeclineBtn = new bb::system::SystemUiButton(trHeadless("decline"));
    m_callNotifDialog->appendButton(m_callNotifDeclineBtn);

    connect(m_callNotifDialog, SIGNAL(finished(bb::platform::NotificationResult::Type)),
            this, SLOT(onIncomingCallDialogFinished(bb::platform::NotificationResult::Type)));
    m_callNotifDialog->show();
}

void HeadlessService::onDeviceLockStateChanged(bb::platform::DeviceLockState::Type newState)
{
    if (newState == bb::platform::DeviceLockState::Unlocked) {
        clearMessageLed();
    }
}

void HeadlessService::onNotificationProfileChanged()
{
    if (!isLedAllowed()) {
        clearMessageLed();
        clearCallLed();
    }
    if (!m_ringing) {
        return;
    }
    const bool alertsOn = m_notifAppSettings && m_notifAppSettings->alertsEnabled();
    const bb::platform::NotificationMode::Type mode = m_notifGlobalSettings
        ? m_notifGlobalSettings->mode()
        : bb::platform::NotificationMode::Normal;
    if (!alertsOn || mode == bb::platform::NotificationMode::AlertsOff ||
        mode == bb::platform::NotificationMode::Silent) {
        m_ringVibrateTimer->stop();
        vibration_request(VIBRATION_INTENSITY_HIGH, 0);
    }
}

bool HeadlessService::isDeviceUnlocked() const
{
    if (m_homeScreen) {
        const bb::platform::DeviceLockState::Type st = m_homeScreen->lockState();
        if (st != bb::platform::DeviceLockState::Unknown) {
            return st == bb::platform::DeviceLockState::Unlocked;
        }
    }
    const int navSt = navigator_get_device_lock_state();
    if (navSt >= 0) {
        return navSt == NAVIGATOR_DEVICE_LOCK_STATE_UNLOCKED;
    }
    QFile f(QLatin1String("/pps/services/navigator/state"));
    if (!f.open(QIODevice::ReadOnly)) {
        return false;
    }
    const QByteArray raw = f.readAll();
    f.close();
    return raw.contains("isDeviceLocked::notLocked");
}

void HeadlessService::onLauncherStartFinished(int exitCode, QProcess::ExitStatus exitStatus)
{
    Q_UNUSED(exitStatus);
    QProcess *proc = qobject_cast<QProcess *>(sender());
    if (!proc) {
        return;
    }
    const QByteArray out = proc->readAll().trimmed();
    if (exitCode != 0 || !out.isEmpty()) {
        qDebug() << "[LockCall] navcontrol launchApp finished rc=" << exitCode << "out=" << out;
    }
    proc->deleteLater();
}

void HeadlessService::onLauncherStartStarted()
{
    QProcess *proc = qobject_cast<QProcess *>(sender());
    if (!proc) {
        return;
    }
    proc->write("exec 3<>/pps/system/navigator/control && print -u3 \"msg::launchApp\\nid::1\\ndat::$M10_DNAME\" && sleep 1\n");
    proc->closeWriteChannel();
}

void HeadlessService::onLauncherStartError(QProcess::ProcessError err)
{
    QProcess *proc = qobject_cast<QProcess *>(sender());
    qWarning() << "[LockCall] navcontrol launchApp error:" << err;
    if (proc && proc->state() == QProcess::NotRunning) {
        proc->deleteLater();
    }
}

void HeadlessService::bringUiToForegroundForVideo()
{
    const QString vfPath = QDir::homePath() + "/lockcall_open_video.txt";
    QFile vf(vfPath);
    if (vf.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        vf.write("1");
        vf.close();
    }

    const QString helper = QFile::exists("/base/bin/__root") ? QString("/base/bin/__root")
                         : (QFile::exists("/base/bin/u_root") ? QString("/base/bin/u_root") : QString());
    if (helper.isEmpty()) {
        return;
    }
    const QString dname = QFileInfo(QDir::currentPath()).fileName();
    if (dname.isEmpty()) {
        return;
    }
    QProcess *proc = new QProcess(this);
    proc->setProcessChannelMode(QProcess::MergedChannels);
    connect(proc, SIGNAL(started()), this, SLOT(onLauncherStartStarted()));
    connect(proc, SIGNAL(error(QProcess::ProcessError)),
            this, SLOT(onLauncherStartError(QProcess::ProcessError)));
    connect(proc, SIGNAL(finished(int,QProcess::ExitStatus)),
            this, SLOT(onLauncherStartFinished(int,QProcess::ExitStatus)));
    QProcessEnvironment env;
    env.insert("PATH", "/proc/boot:/bin:/usr/bin:/sbin:/usr/sbin:/base/bin");
    env.insert("HOME", "/root");
    env.insert("M10_DNAME", dname);
    proc->setProcessEnvironment(env);
    qDebug() << "[LockCall] navcontrol launchApp dname=" << dname;
    proc->start(helper, QStringList());
}

void HeadlessService::onIncomingCallDialogFinished(bb::platform::NotificationResult::Type result)
{
    if (!m_callNotifDialog) {
        return;
    }
    bb::system::SystemUiButton *sel = m_callNotifDialog->buttonSelection();
    const bool wasAccept = (m_callNotifAcceptBtn && sel == m_callNotifAcceptBtn);
    const bool wasDecline = (m_callNotifDeclineBtn && sel == m_callNotifDeclineBtn);
    const bool wasInCallDlg = m_inLockCallDialog;
    const QString caller = m_ringingCallerName;
    dismissIncomingCallDialog();

    if (result == bb::platform::NotificationResult::Error) {
        qWarning() << "[Call] NotificationDialog error";
        return;
    }
    if (wasInCallDlg) {
        if (wasDecline) {
            QNetworkReply *reply = postJson("/call/hangup", QVariantMap());
            connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        }
        return;
    }
    if (wasAccept && m_ringing) {
        m_ringing = false;
        m_ringVibrateTimer->stop();
        vibration_request(VIBRATION_INTENSITY_HIGH, 0);
        clearCallLed();
        clearIncomingCallSystemNotification();
        QNetworkReply *reply = postJson("/call/accept", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        showActiveLockCallDialog(caller);
        return;
    }
    if (wasDecline && m_ringing) {
        m_ringing = false;
        clearCallLed();
        clearIncomingCallSystemNotification();
        QNetworkReply *reply = postJson("/call/hangup", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

bool HeadlessService::hasRootLockOverlay() const
{
    const bool hasRoot = QFile::exists("/base/bin/__root") || QFile::exists("/base/bin/u_root");
    if (!hasRoot) {
        return false;
    }
    const QString appDir = QCoreApplication::applicationDirPath();
    const QString curDir = QDir::currentPath();
    const QString overlay = firstExistingPath(QStringList()
        << (appDir + "/m10-lockcall")
        << (curDir + "/app/native/m10-lockcall"));
    const QString patcher = firstExistingPath(QStringList()
        << (appDir + "/m10-install-patcher")
        << (curDir + "/app/native/m10-install-patcher"));
    return !overlay.isEmpty() && QFile::exists(overlay) && !patcher.isEmpty() && QFile::exists(patcher);
}

void HeadlessService::writeLockCallState(const QString &state, const QString &callerName, const QString &callType)
{
    const QString path = QDir::homePath() + "/lockcall_state.txt";
    QFile f(path);
    if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        return;
    }
    QString out;
    out += "state=" + state + "\n";
    out += "caller=" + QString(callerName).replace('\n', ' ') + "\n";
    out += "call_type=" + callType + "\n";
    out += "avatar_path=" + QString(m_ringingAvatarPath).replace('\n', ' ') + "\n";
    out += "lbl_incoming=" + (callType == "video" ? trHeadless("incomingVideoCall") : trHeadless("incomingVoiceCall")) + "\n";
    out += "lbl_connected=" + trHeadless("inCallTitle") + "\n";
    out += "lbl_answer=" + trHeadless("answer") + "\n";
    out += "lbl_decline=" + trHeadless("decline") + "\n";
    out += "lbl_hangup=" + trHeadless("decline") + "\n";
    out += "lbl_mute=" + trHeadless("muteMic") + "\n";
    out += "lbl_unmute=" + trHeadless("unmuteMic") + "\n";
    out += "lbl_speaker=" + trHeadless("speakerOn") + "\n";
    out += "lbl_video=" + trHeadless("cameraOn") + "\n";
    out += "muted=" + QString::number(m_lockMuted ? 1 : 0) + "\n";
    out += "speaker=" + QString::number(m_lockSpeaker ? 1 : 0) + "\n";
    out += "connected_ts=" + QString::number(m_lockConnectedTs) + "\n";
    f.write(out.toUtf8());
    f.close();
    f.setPermissions(QFile::ReadOwner | QFile::WriteOwner | QFile::ReadGroup | QFile::WriteGroup | QFile::ReadOther | QFile::WriteOther);
}

void HeadlessService::onLockOverlayStarted()
{
    QProcess *proc = qobject_cast<QProcess *>(sender());
    if (!proc) {
        return;
    }
    proc->write(
        "cd /\n"
        "umask 077\n"
        "D=/var/tmp/m10-lc\n"
        "mkdir -p \"$D\" && chmod 700 \"$D\" || exit 1\n"
        "H=\"$D/m10-install-patcher\"\n"
        "B=\"$D/m10-lockcall\"\n"
        "cp \"$M10_LC_PATCHER\" \"$H\" && chmod 700 \"$H\" && /proc/boot/pathtrust \"!$H\" >/dev/null 2>&1\n"
        "cp \"$M10_LC_BIN\" \"$B\" && chmod 700 \"$B\" && /proc/boot/pathtrust \"!$B\" >/dev/null 2>&1\n"
        "\"$H\" \"$B\" \"$M10_LC_STATE\" \"$M10_LC_ACTION\" \"$M10_LC_LOG\" \"$M10_LC_PPID\" </dev/null >/dev/null 2>&1\n"
        "rm -f \"$H\"\n");
    proc->closeWriteChannel();
}

void HeadlessService::onLockOverlayError(QProcess::ProcessError err)
{
    QProcess *proc = qobject_cast<QProcess *>(sender());
    qWarning() << "[LockCall] overlay launch error:" << err;
    if (proc && proc->state() == QProcess::NotRunning) {
        const QString caller = proc->property("caller").toString();
        const QString ctype = proc->property("ctype").toString();
        proc->deleteLater();
        if (m_lockOverlayActive && m_ringing) {
            m_lockOverlayActive = false;
            showIncomingCallDialog(caller, ctype);
        }
    }
}

void HeadlessService::onLockOverlayFinished(int exitCode, QProcess::ExitStatus exitStatus)
{
    QProcess *proc = qobject_cast<QProcess *>(sender());
    if (!proc) {
        return;
    }
    const QString caller = proc->property("caller").toString();
    const QString ctype = proc->property("ctype").toString();
    proc->deleteLater();
    if (exitStatus != QProcess::NormalExit || exitCode != 0) {
        qWarning() << "[LockCall] launch failed rc=" << exitCode << "-> falling back to NotificationDialog";
        if (m_lockOverlayActive && m_ringing) {
            m_lockOverlayActive = false;
            showIncomingCallDialog(caller, ctype);
        }
        return;
    }
    if (m_lockOverlayActive && !m_lockCallPollTimer->isActive()) {
        m_lockCallPollTimer->start();
    }
    qDebug() << "[LockCall] launched overlay caller=" << caller;
}

void HeadlessService::launchLockCallOverlay(const QString &callerName, const QString &callType, const QString &avatarPath)
{
    dismissIncomingCallDialog();
    m_ringingCallerName = callerName;
    m_ringingCallType = callType;
    m_ringingAvatarPath = avatarPath;
    m_lockMuted = false;
    m_lockSpeaker = false;
    m_lockConnectedTs = 0;
    m_lockOverlayActive = true;

    const QString home = QDir::homePath();
    const QString stateFile = home + "/lockcall_state.txt";
    const QString actionFile = home + "/lockcall_action.txt";
    const QString logFile = home + "/lockcall.log";
    QFile::remove(actionFile);
    QFile::remove(home + "/lockcall_speaker.txt");
    writeLockCallState(QLatin1String("ringing"), callerName, callType);

    const QString helper = QFile::exists("/base/bin/__root") ? "/base/bin/__root" : "/base/bin/u_root";
    const QString appDir = QCoreApplication::applicationDirPath();
    const QString curDir = QDir::currentPath();
    const QString overlay = firstExistingPath(QStringList()
        << (appDir + "/m10-lockcall")
        << (curDir + "/app/native/m10-lockcall"));
    const QString patcher = firstExistingPath(QStringList()
        << (appDir + "/m10-install-patcher")
        << (curDir + "/app/native/m10-install-patcher"));

    QProcess *proc = new QProcess(this);
    proc->setProperty("caller", callerName);
    proc->setProperty("ctype", callType);
    QProcessEnvironment env;
    env.insert("PATH", "/proc/boot:/bin:/usr/bin:/sbin:/usr/sbin:/base/bin");
    env.insert("HOME", "/root");
    env.insert("M10_LC_BIN", overlay);
    env.insert("M10_LC_PATCHER", patcher);
    env.insert("M10_LC_STATE", stateFile);
    env.insert("M10_LC_ACTION", actionFile);
    env.insert("M10_LC_LOG", logFile);
    env.insert("M10_LC_PPID", QString::number((qulonglong)QCoreApplication::applicationPid()));
    proc->setProcessEnvironment(env);
    connect(proc, SIGNAL(started()), this, SLOT(onLockOverlayStarted()));
    connect(proc, SIGNAL(error(QProcess::ProcessError)),
            this, SLOT(onLockOverlayError(QProcess::ProcessError)));
    connect(proc, SIGNAL(finished(int,QProcess::ExitStatus)),
            this, SLOT(onLockOverlayFinished(int,QProcess::ExitStatus)));
    proc->start(helper, QStringList());
    if (!m_lockCallPollTimer->isActive()) {
        m_lockCallPollTimer->start();
    }
}

void HeadlessService::stopLockCallOverlay(const QString &finalState)
{
    m_lockCallPollTimer->stop();
    if (m_callAudio) {
        m_callAudio->stopPlayback();
    }
    if (m_lockOverlayActive) {
        m_lockOverlayActive = false;
        m_lockConnectedTs = 0;
        writeLockCallState(finalState, m_ringingCallerName, m_ringingCallType);
    }
}

void HeadlessService::onLockCallActionPoll()
{
    const bool audioRunning = (m_callAudio && m_callAudio->isCallAudioRunning());
    if (!m_lockOverlayActive && !m_pendingVideoOpen && !audioRunning) {
        m_lockCallPollTimer->stop();
        return;
    }
    if (m_pendingVideoOpen) {
        const QString vfPath = QDir::homePath() + "/lockcall_open_video.txt";
        if (m_videoLaunchRetries > 0 && isUiForeground() && isDeviceUnlocked() && !QFile::exists(vfPath)) {
            qDebug() << "[LockCall] UI foregrounded & consumed call_video after attempt=" << m_videoLaunchRetries;
            m_pendingVideoOpen = false;
            m_videoUnlockTicks = 0;
            m_videoLaunchRetries = 0;
            dismissIncomingCallDialog();
            if (audioRunning && isUiAlive()) {
                m_callAudio->stopPlayback();
            }
            return;
        }
        if (isDeviceUnlocked()) {
            ++m_videoUnlockTicks;
            if (m_videoUnlockTicks == 3 || m_videoUnlockTicks == 7 || m_videoUnlockTicks == 12) {
                ++m_videoLaunchRetries;
                qDebug() << "[LockCall] device unlocked tick=" << m_videoUnlockTicks
                         << "attempt=" << m_videoLaunchRetries << "-> bringing UI to foreground";
                dismissIncomingCallDialog();
                bringUiToForegroundForVideo();
            } else if (m_videoUnlockTicks >= 20) {
                qDebug() << "[LockCall] pendingVideoOpen timed out after attempts=" << m_videoLaunchRetries;
                m_pendingVideoOpen = false;
                m_videoUnlockTicks = 0;
                m_videoLaunchRetries = 0;
                if (audioRunning && isUiAlive()) {
                    m_callAudio->stopPlayback();
                }
            }
        } else {
            m_videoUnlockTicks = 0;
        }
        return;
    }
    if ((isUiForeground() && isDeviceUnlocked()) || (audioRunning && isUiAlive())) {
        qDebug() << "[LockCall] UI alive/foreground -> releasing headless audio & yielding lock overlay";
        m_pendingVideoOpen = false;
        clearCallLed();
        dismissIncomingCallDialog();
        if (m_callAudio) {
            m_callAudio->stopPlayback();
        }
        stopLockCallOverlay(QLatin1String("ui_foreground"));
        return;
    }
    if (!m_lockOverlayActive) {
        return;
    }
    const QString home = QDir::homePath();
    const QString actionPath = home + "/lockcall_action.txt";
    QFile f(actionPath);
    if (!f.exists() || !f.open(QIODevice::ReadOnly)) {
        return;
    }
    const QString act = QString::fromUtf8(f.readAll()).trimmed();
    f.close();
    QFile::remove(actionPath);
    if (act.isEmpty()) {
        return;
    }
    qDebug() << "[LockCall] action=" << act;
    if (act == "accept") {
        m_ringing = false;
        m_ringVibrateTimer->stop();
        vibration_request(VIBRATION_INTENSITY_HIGH, 0);
        clearCallLed();
        clearIncomingCallSystemNotification();
        m_lockConnectedTs = QDateTime::currentMSecsSinceEpoch() / 1000;
        writeLockCallState(QLatin1String("connected"), m_ringingCallerName, m_ringingCallType);
        QNetworkReply *reply = postJson("/call/accept", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    } else if (act == "decline" || act == "hangup") {
        m_ringing = false;
        m_ringVibrateTimer->stop();
        vibration_request(VIBRATION_INTENSITY_HIGH, 0);
        clearCallLed();
        clearIncomingCallSystemNotification();
        stopLockCallOverlay(QLatin1String("ended"));
        QNetworkReply *reply = postJson("/call/hangup", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    } else if (act == "mute") {
        m_lockMuted = !m_lockMuted;
        if (m_callAudio && m_callAudio->isCallAudioRunning()) {
            m_callAudio->setMuted(m_lockMuted);
        }
        writeLockCallState(m_lockConnectedTs > 0 ? QLatin1String("connected") : QLatin1String("ringing"),
                           m_ringingCallerName, m_ringingCallType);
        QVariantMap body;
        body.insert("audio_enabled", !m_lockMuted);
        QNetworkReply *reply = postJson("/call/media", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    } else if (act == "speaker") {
        m_lockSpeaker = !m_lockSpeaker;
        if (m_callAudio && m_callAudio->isCallAudioRunning()) {
            m_callAudio->setAudioRoute(m_lockSpeaker ? CallAudioPlayer::RouteSpeaker : CallAudioPlayer::RouteAuto);
        }
        writeLockCallState(m_lockConnectedTs > 0 ? QLatin1String("connected") : QLatin1String("ringing"),
                           m_ringingCallerName, m_ringingCallType);
        QFile sf(home + "/lockcall_speaker.txt");
        if (sf.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
            sf.write(m_lockSpeaker ? "1" : "0");
            sf.close();
        }
    } else if (act == "video") {
        // Close lock overlay without stopping m_callAudio or m_lockCallPollTimer so audio continues while unlocking.
        m_lockOverlayActive = false;
        writeLockCallState(QLatin1String("ui_foreground"), m_ringingCallerName, m_ringingCallType);
        m_pendingVideoOpen = true;
        m_videoUnlockTicks = 0;
        m_videoLaunchRetries = 0;
        if (isDeviceUnlocked()) {
            m_pendingVideoOpen = true;
            m_videoLaunchRetries = 1;
            m_videoUnlockTicks = 3;
            bringUiToForegroundForVideo();
        } else {
            qDebug() << "[LockCall] waiting for device unlock -> auto-open call_video";
        }
    }
}
