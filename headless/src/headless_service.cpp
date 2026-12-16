#include "headless_service.h"

#include <bb/data/JsonDataAccess>
#include <bb/platform/Notification>
#include <bb/platform/NotificationType>
#include <QByteArray>
#include <QCoreApplication>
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
#include <unistd.h>

using namespace bb::data;

static const char *kIncomingCallNotifKey = "incoming_call";

static void clearIncomingCallSystemNotification()
{
    const QString key = QString::fromLatin1(kIncomingCallNotifKey);
    bb::platform::Notification::clearEffects(key);
    bb::platform::Notification::deleteFromInbox(key);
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
    , m_eventsReply(0)
    , m_hub(new HubIntegration(this))
    , m_invoke(new bb::system::InvokeManager(this))
    , m_callNotifDialog(0)
    , m_callNotifAcceptBtn(0)
    , m_callNotifDeclineBtn(0)
    , m_shuttingDown(false)
    , m_daemonReady(false)
    , m_polling(false)
    , m_primed(false)
    , m_ringing(false)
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

    connect(m_netConfig, SIGNAL(onlineStateChanged(bool)), this, SLOT(onNetworkChanged()));
    connect(m_netConfig, SIGNAL(configurationChanged(const QNetworkConfiguration &)), this, SLOT(onNetworkChanged()));

    connect(m_invoke, SIGNAL(invoked(const bb::system::InvokeRequest &)),
            this, SLOT(onInvoked(const bb::system::InvokeRequest &)));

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
    const int goLimitMiB = qMax(20, (capMiB * 4) / 5);

    QProcessEnvironment env = QProcessEnvironment::systemEnvironment();
    env.insert("SSL_CERT_FILE", certPath);
    env.insert("GOMEMLIMIT", QString("%1MiB").arg(goLimitMiB));
    env.insert("GOGC", "50");
    qDebug() << "Headless RLIMIT_DATA=" << capMiB << "MiB, GOMEMLIMIT=" << goLimitMiB << "MiB";
    m_daemon->setProcessEnvironment(env);

    QStringList args;
    args << "-addr" << "127.0.0.1:18080" << "-data" << (QDir::homePath() + "/messenger-data");
    m_daemon->setProcessChannelMode(QProcess::MergedChannels);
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
    m_restartTimer->start();
}

void HeadlessService::onNetworkChanged()
{
    if (!m_shuttingDown && m_daemonReady && m_netConfig && m_netConfig->isOnline()) {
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

void HeadlessService::onInvoked(const bb::system::InvokeRequest &req)
{
    qDebug() << "Headless invoked action=" << req.action() << "mime=" << req.mimeType() << "uri=" << req.uri();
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

static QByteArray readDaemonAuthToken()
{
    QFile f(QDir::homePath() + "/messenger-data/api.token");
    if (!f.open(QIODevice::ReadOnly)) {
        return QByteArray();
    }
    return f.readAll().trimmed();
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
    if (m_shuttingDown) {
        return;
    }
    QNetworkReply *reply = getRequest("/health");
    connect(reply, SIGNAL(finished()), this, SLOT(onHealthFinished()));
}

void HeadlessService::onHealthFinished()
{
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
    const QString path = QString("/events?since=%1&timeout=25").arg(m_sinceSeq);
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
    const qulonglong seq = payload.value("seq").toULongLong();
    if (seq > m_sinceSeq) {
        m_sinceSeq = seq;
    }

    bool pendingRinging = false;
    QString pendingCallerName;
    QString pendingCallType;
    QString pendingConference;

    const QVariantList evts = payload.value("events").toList();
    for (int i = 0; i < evts.size(); ++i) {
        const QVariantMap ev = evts.at(i).toMap();
        const QString type = ev.value("type").toString();
        if (type == "thread_update" && ev.contains("thread")) {
            const QVariantMap th = ev.value("thread").toMap();
            const QString tid = QString::number(th.value("id").toLongLong());
            const QString tname = th.value("name").toString().trimmed();
            if (!tid.isEmpty() && !HubIntegration::isPlaceholderTitle(tname)) {
                m_threadNames.insert(tid, tname);
                if (m_hub) {
                    m_hub->updateThreadTitle(tid, tname);
                }
            }
        } else if (type == "message" && ev.contains("message")) {
            if (!wasPrimed) {
                continue;
            }
            const QVariantMap msg = ev.value("message").toMap();
            if (msg.value("is_self").toBool() || isUiForeground()) {
                continue;
            }
            const QString tid = QString::number(msg.value("thread_id").toLongLong());
            postMessageNotification(tid, msg);
        } else if (type == "call" && ev.contains("call")) {
            const QVariantMap c = ev.value("call").toMap();
            const QString st = c.value("state").toString();
            const QString conf = c.value("conference_name").toString();
            QString caller = c.value("caller_name").toString().trimmed();
            if (caller.isEmpty()) {
                caller = c.value("caller_id").toString().trimmed();
            }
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
                pendingConference = conf;
            } else if (st == "connected" || st == "dismissed" || st == "ended") {
                m_ringing = false;
                pendingRinging = false;
                dismissIncomingCallDialog();
                clearIncomingCallSystemNotification();
            }
        }
    }

    if (pendingRinging && !isUiForeground()) {
        if (!m_callNotifDialog || m_ringingConference != pendingConference) {
            showIncomingCallDialog(pendingCallerName, pendingCallType);
        }
        m_ringingConference = pendingConference;

        bb::system::InvokeRequest callReq;
        callReq.setTarget("com.NhatLee.MessengerX");
        callReq.setAction("bb.action.OPEN");
        callReq.setMimeType("text/plain");
        callReq.setData(QByteArray("call_open"));

        bb::platform::Notification notif(QString::fromLatin1(kIncomingCallNotifKey));
        notif.setIconUrl(QUrl::fromLocalFile(HubIntegration::publicAssetPath() + QLatin1String("ic_hub_in_unread_logo.png")));
        notif.setTitle(pendingCallType == "video" ? QString("Incoming video call") : QString("Incoming voice call"));
        notif.setBody(pendingCallerName.isEmpty() ? QString("Messenger call") : pendingCallerName);
        notif.setInvokeRequest(callReq);
        notif.notify();
    }

    QTimer::singleShot(50, this, SLOT(pollEvents()));
}

void HeadlessService::postMessageNotification(const QString &threadId, const QVariantMap &msg)
{
    if (threadId.isEmpty()) {
        return;
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.sync();
    const QSet<QString> muted = QSet<QString>::fromList(settings.value("ui/mutedThreads").toStringList());
    if (muted.contains(threadId)) {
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

    QString body = msg.value("text").toString().trimmed();
    if (body.isEmpty()) {
        const QString kind = msg.value("kind").toString();
        if (kind == "image") {
            body = "[Image]";
        } else if (kind == "video") {
            body = "[Video]";
        } else if (kind == "audio") {
            body = "[Voice message]";
        } else if (kind == "file") {
            body = "[File]";
        } else {
            body = "New message";
        }
    }

    const qint64 ts = msg.value("timestamp_ms").toLongLong();
    const bool hubOk = (m_hub && m_hub->upsertThreadItem(threadId, title, body, ts, false));
    if (!hubOk) {
        qWarning() << "[Hub] upsertThreadItem failed for" << threadId << "- falling back to system Notification";
    }

    bb::system::InvokeRequest req;
    req.setTarget("com.NhatLee.MessengerX");
    req.setAction("bb.action.OPEN");
    req.setMimeType("text/plain");
    req.setData(threadId.toUtf8());

    bb::platform::Notification notif(notifKeyForThread(threadId));
    if (hubOk) {
        notif.setType(bb::platform::NotificationType::HubOff);
        notif.setIconUrl(QUrl::fromLocalFile(HubIntegration::publicAssetPath() + QLatin1String("ic_hub_in_unread_logo.png")));
    }
    notif.setTitle(title);
    notif.setBody(body);
    notif.setInvokeRequest(req);
    notif.notify();
}

void HeadlessService::dismissIncomingCallDialog()
{
    m_ringingConference.clear();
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
    m_callNotifDialog = new bb::platform::NotificationDialog(this);
    m_callNotifDialog->setTitle(callType == "video"
        ? QString("Incoming video call \u2014 MessengerX")
        : QString("Incoming voice call \u2014 MessengerX"));
    m_callNotifDialog->setBody(callerName.isEmpty() ? QString("Messenger call") : callerName);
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

void HeadlessService::onIncomingCallDialogFinished(bb::platform::NotificationResult::Type result)
{
    if (!m_callNotifDialog) {
        return;
    }
    bb::system::SystemUiButton *sel = m_callNotifDialog->buttonSelection();
    const bool wasDecline = (m_callNotifDeclineBtn && sel == m_callNotifDeclineBtn);
    dismissIncomingCallDialog();

    if (result == bb::platform::NotificationResult::Error) {
        qWarning() << "[Call] NotificationDialog error";
        return;
    }
    if (wasDecline && m_ringing) {
        m_ringing = false;
        clearIncomingCallSystemNotification();
        QNetworkReply *reply = postJson("/call/hangup", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}
