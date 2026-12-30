#include "backend.h"
#include "log_sanitizer.h"
#include "gif_animator.h"
#include "i18n.h"

#include <bb/AbstractBpsEventHandler>
#include <bb/ApplicationInfo>
#include <bb/cascades/Application>
#include <bb/cascades/Color>
#include <bb/cascades/ScreenIdleMode>
#include <bb/cascades/ThemeSupport>
#include <bb/cascades/VisualStyle>
#include <bb/cascades/Window>
#include <bb/ImageData>
#include <bb/PixelFormat>
#include <bb/data/JsonDataAccess>
#include <bb/platform/NotificationDefaultApplicationSettings>
#include <bb/platform/NotificationPolicy>
#include <bb/device/DisplayInfo>
#include <bb/device/DisplayTechnology>
#include <bb/device/HardwareInfo>
#include <bb/platform/HomeScreen>
#include <bb/platform/Notification>
#include <bb/platform/NotificationDialog>
#include <bb/platform/NotificationType>
#include <bb/system/CardDoneMessage>
#include <bb/system/Clipboard>
#include <bb/system/InvokeAction>
#include <bb/system/InvokeManager>
#include <bb/system/InvokeQueryTargetsReply>
#include <bb/system/InvokeQueryTargetsRequest>
#include <bb/system/InvokeRequest>
#include <bb/system/InvokeTarget>
#include <bb/system/InvokeTargetReply>
#include <bb/system/SystemListDialog>
#include <bb/system/SystemUiButton>
#include <bps/geolocation.h>
#include <bps/navigator.h>
#include <QCoreApplication>
#include <QCryptographicHash>
#include <QDate>
#include <QDateTime>
#include <QDebug>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QUuid>
#include <QHash>
#include <QLocale>
#include <QMap>
#include <QNetworkRequest>
#include <QProcessEnvironment>
#include <QSettings>
#include <QStringList>
#include <QtAlgorithms>
#include <QUrl>

#include <arpa/inet.h>
#include <cstring>
#include <fcntl.h>

static bool textHasEmojiGlyph(const QString &text);
#include <netinet/in.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <unistd.h>

static QByteArray g_cachedDaemonToken;

static void invalidateDaemonAuthToken()
{
    g_cachedDaemonToken.clear();
}

static QByteArray readDaemonAuthToken()
{
    if (!g_cachedDaemonToken.isEmpty()) {
        return g_cachedDaemonToken;
    }
    QFile f(QDir::homePath() + "/messenger-data/api.token");
    if (!f.open(QIODevice::ReadOnly)) {
        return QByteArray();
    }
    g_cachedDaemonToken = f.readAll().trimmed();
    return g_cachedDaemonToken;
}

static QString threadInitials(const QString &name);
static QString threadColorHex(qint64 id);

static void sendSyncLoopbackHangup()
{
    int fd = ::socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) {
        return;
    }
    struct timeval tv;
    tv.tv_sec = 0;
    tv.tv_usec = 800000;
    ::setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));
    ::setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    struct sockaddr_in addr;
    std::memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons(18080);
    addr.sin_addr.s_addr = ::inet_addr("127.0.0.1");
    if (::connect(fd, reinterpret_cast<struct sockaddr *>(&addr), sizeof(addr)) == 0) {
        QByteArray req = "POST /call/hangup HTTP/1.0\r\n"
                         "Host: 127.0.0.1:18080\r\n";
        const QByteArray tok = readDaemonAuthToken();
        if (!tok.isEmpty()) {
            req += "X-MessengerX-Token: " + tok + "\r\n";
        }
        req += "Content-Type: application/json\r\n"
               "Content-Length: 2\r\n\r\n{}";
        ::send(fd, req.constData(), static_cast<size_t>(req.size()), 0);
        char buf[256];
        ::recv(fd, buf, sizeof(buf), 0);
    }
    ::close(fd);
}

static QString toFileUri(const QString &path);

using namespace bb::cascades;
using namespace bb::data;

static QString toFileUri(const QString &path);
static QString resolveAvatarUri(const QString &fileUri, bool square);
static QString formatFileSize(qint64 bytes);

Backend::Backend(QObject *parent)
    : QObject(parent)
    , m_daemon(new QProcess(this))
    , m_nam(new QNetworkAccessManager(this))
    , m_healthTimer(new QTimer(this))
    , m_eventsReply(0)
    , m_nativeReply(0)
    , m_nativeCancelReply(0)
    , m_callAudio(new CallAudioPlayer(this))
    , m_callVideo(new CallVideoPlayer(this))
    , m_hub(new HubIntegration(this))
    , m_invoke(new bb::system::InvokeManager(this))
    , m_callNotifDialog(0)
    , m_callNotifAcceptBtn(0)
    , m_callNotifDeclineBtn(0)
    , m_inLockCallDialog(false)
    , m_hasRemoteVideo(false)
    , m_hasLocalVideo(false)
    , m_callMuted(false)
    , m_callCameraEnabled(true)
    , m_callSpeaker(false)
    , m_callAudioRoute(CallAudioPlayer::RouteAuto)
    , m_audioRouteDialog(0)
    , m_callProximityNear(false)
    , m_callSheetOpen(false)
    , m_callProximity(0)
    , m_callMinimized(false)
    , m_callSeconds(0)
    , m_callDurationTimer(new QTimer(this))
    , m_remoteVideoIdleTimer(new QTimer(this))
    , m_typingTimer(new QTimer(this))
    , m_peerTypingTimer(new QTimer(this))
    , m_typingActive(false)
    , m_outboxFlushing(false)
    , m_appLockEnabled(false)
    , m_appLocked(false)
    , m_appLockAutoSeconds(60)
    , m_backgroundedAtMs(0)
    , m_lastSendMs(0)
    , m_lightMode(false)
    , m_compactMode(false)
    , m_bbmStyle(false)
    , m_bbmSwitching(false)
    , m_bbmTargetStyle(false)
    , m_bbmSwitchTimeoutTimer(new QTimer(this))
    , m_isPassport(bb::device::DisplayInfo().pixelSize().width() >= 1400)
    , m_showNicknames(true)
    , m_fontSizeLevel(1)
    , m_menuFontSizeLevel(1)
    , m_showArchived(false)
    , m_showRequests(false)
    , m_showUnreadOnly(false)
    , m_requestsCount(0)
    , m_compressImages(false)
    , m_activeStatusVisible(true)
    , m_sendReadReceipts(true)
    , m_vibrateOnRing(true)
    , m_cacheFileCount(0)
    , m_unreadTotal(0)
    , m_shuttingDown(false)
    , m_daemonReady(false)
    , m_loggedIn(false)
    , m_connected(false)
    , m_e2eeConnected(false)
    , m_historyEnrolled(false)
    , m_pinBusy(false)
    , m_busy(false)
    , m_polling(false)
    , m_threadsRefreshing(false)
    , m_threadsRefreshPending(false)
    , m_threadsRefreshTimer(new QTimer(this))
    , m_threadsRebuildTimer(new QTimer(this))
    , m_messagesRebuildTimer(new QTimer(this))
    , m_participantsVersion(0)
    , m_globalSearchTimer(new QTimer(this))
    , m_draftSaveTimer(new QTimer(this))
    , m_sinceSeq(0)
    , m_baseUrl("http://127.0.0.1:18080")
    , m_statusText("Starting local Messenger engine...")
    , m_activeThreadOnline(false)
    , m_activeThreadLastActiveMs(0)
    , m_activeThreadEncrypted(false)
    , m_activeThreadCanCall(false)
    , m_activeThreadIsGroup(false)
    , m_activeThreadIsRequest(false)
    , m_activeThreadThemeFbid(0)
    , m_activeThreadDisappearingTtl(0)
    , m_activeThreadMemberCount(0)
    , m_activeThreadIsCommunity(false)
    , m_highlightTimer(new QTimer(this))
    , m_activeThreadReadWatermarkMs(0)
    , m_activeThreadDeliveredWatermarkMs(0)
    , m_hasMoreHistory(false)
    , m_chatRequestSerial(0)
    , m_autoLoginTried(false)
    , m_appFullscreen(true)
    , m_appAsleep(false)
    , m_homeScreen(new bb::platform::HomeScreen(this))
    , m_uiFgLockFd(-1)
    , m_uiAliveLockFd(-1)
    , m_healthMissCount(0)
    , m_healthInFlight(false)
    , m_pendingCallAccept(false)
    , m_pendingCallVideo(false)
    , m_updateChecking(false)
    , m_updateAvailable(false)
    , m_updateDownloading(false)
    , m_updateProgress(0)
    , m_updateManualCheck(false)
    , m_autoUpdateChecked(false)
    , m_voiceRecorder(new VoiceRecorder(this))
    , m_voiceTimer(new QTimer(this))
    , m_voiceRecording(false)
    , m_voiceSeconds(0)
    , m_voicePreviewReady(false)
    , m_voicePreviewDurationMs(0)
    , m_mediaPreviewBusy(false)
    , m_mediaPreviewRevision(0)
    , m_waitingCameraPhoto(false)
    , m_geoLocator(0)
    , m_geoTimeout(0)
    , m_liveLocationActive(false)
    , m_liveLocationEndMs(0)
    , m_liveLocationLastFixMs(0)
    , m_liveLocationTimer(new QTimer(this))
    , m_messagePopupVisible(false)
    , m_messagePopupTimer(new QTimer(this))
    , m_gifReply(0)
    , m_gifLoading(false)
    , m_stickerReply(0)
    , m_stickerLoading(false)
    , m_nativeCanCancel(false)
    , m_threadsModel(new ArrayDataModel(this))
    , m_communityThreadsModel(new ArrayDataModel(this))
    , m_messagesModel(new ArrayDataModel(this))
    , m_contactsModel(new ArrayDataModel(this))
    , m_contactSearchTimer(new QTimer(this))
    , m_contactSearchSeq(0)
    , m_contactSearching(false)
    , m_storiesModel(new ArrayDataModel(this))
    , m_storiesReply(0)
    , m_storyPreviewReply(0)
    , m_storyBucketReply(0)
    , m_storyMediaReply(0)
    , m_storiesActive(false)
    , m_storiesLoading(false)
    , m_storyBucketLoading(false)
    , m_storyMediaLoading(false)
{
    QSettings settings("Nhatu3rn", "Messenger10");
    m_savedXs = settings.value("cookies/xs").toString();
    m_savedCUser = settings.value("cookies/c_user").toString();
    m_savedDatr = settings.value("cookies/datr").toString();
    m_savedRaw = settings.value("cookies/raw").toString();
    m_dismissedUpdateVersion = settings.value("update/dismissedVersion").toString();
    {
        const QVariantMap savedColors = settings.value("ui/threadThemeColors").toMap();
        for (QVariantMap::const_iterator it = savedColors.constBegin(); it != savedColors.constEnd(); ++it) {
            const QString val = it.value().toString().trimmed();
            if (!it.key().isEmpty() && val.startsWith("#")) {
                m_threadAccentColors.insert(it.key(), val);
            }
        }
        m_savedAccounts = settings.value("ui/savedAccounts").toList();
        m_giphyApiKey = settings.value("ui/giphyApiKey").toString().trimmed();
        const QVariantMap savedCommNames = settings.value("ui/communityNames").toMap();
        for (QVariantMap::const_iterator it = savedCommNames.constBegin(); it != savedCommNames.constEnd(); ++it) {
            const QString val = it.value().toString().trimmed();
            if (!it.key().isEmpty() && !val.isEmpty()) {
                m_communityNames.insert(it.key(), val);
            }
        }
    }

    connect(m_daemon, SIGNAL(readyReadStandardOutput()), this, SLOT(onDaemonOutput()));
    connect(m_daemon, SIGNAL(readyReadStandardError()), this, SLOT(onDaemonOutput()));
    connect(m_daemon, SIGNAL(error(QProcess::ProcessError)), this, SLOT(onDaemonError(QProcess::ProcessError)));
    connect(m_daemon, SIGNAL(finished(int, QProcess::ExitStatus)), this, SLOT(onDaemonFinished(int, QProcess::ExitStatus)));

    m_healthTimer->setInterval(120);
    connect(m_healthTimer, SIGNAL(timeout()), this, SLOT(probeHealth()));

    m_callDurationTimer->setInterval(1000);
    connect(m_callDurationTimer, SIGNAL(timeout()), this, SLOT(onCallTick()));

    m_remoteVideoIdleTimer->setSingleShot(true);
    m_remoteVideoIdleTimer->setInterval(2200);
    connect(m_remoteVideoIdleTimer, SIGNAL(timeout()), this, SLOT(onRemoteVideoIdle()));

    m_typingTimer->setSingleShot(true);
    m_typingTimer->setInterval(3000);
    connect(m_typingTimer, SIGNAL(timeout()), this, SLOT(onTypingTimeout()));

    m_peerTypingTimer->setSingleShot(true);
    m_peerTypingTimer->setInterval(6000);
    connect(m_peerTypingTimer, SIGNAL(timeout()), this, SLOT(onPeerTypingTimeout()));

    m_voiceTimer->setInterval(1000);
    connect(m_voiceTimer, SIGNAL(timeout()), this, SLOT(onVoiceTick()));

    m_liveLocationTimer->setInterval(30000);
    connect(m_liveLocationTimer, SIGNAL(timeout()), this, SLOT(onLiveLocationTick()));

    m_messagePopupTimer->setSingleShot(true);
    m_messagePopupTimer->setInterval(4000);
    connect(m_messagePopupTimer, SIGNAL(timeout()), this, SLOT(onMessagePopupTimeout()));

    m_highlightTimer->setSingleShot(true);
    m_highlightTimer->setInterval(1800);
    connect(m_highlightTimer, SIGNAL(timeout()), this, SLOT(onHighlightTimeout()));

    m_threadsRefreshTimer->setSingleShot(true);
    m_threadsRefreshTimer->setInterval(300);
    connect(m_threadsRefreshTimer, SIGNAL(timeout()), this, SLOT(doRefreshThreads()));

    m_threadsRebuildTimer->setSingleShot(true);
    m_threadsRebuildTimer->setInterval(250);
    connect(m_threadsRebuildTimer, SIGNAL(timeout()), this, SLOT(flushThreadsModelRebuild()));

    m_messagesRebuildTimer->setSingleShot(true);
    m_messagesRebuildTimer->setInterval(35);
    connect(m_messagesRebuildTimer, SIGNAL(timeout()), this, SLOT(flushMessagesModelRebuild()));

    m_globalSearchTimer->setSingleShot(true);
    m_globalSearchTimer->setInterval(250);
    connect(m_globalSearchTimer, SIGNAL(timeout()), this, SLOT(runGlobalSearch()));

    m_draftSaveTimer->setSingleShot(true);
    m_draftSaveTimer->setInterval(600);
    connect(m_draftSaveTimer, SIGNAL(timeout()), this, SLOT(flushDrafts()));

    m_contactSearchTimer->setSingleShot(true);
    m_contactSearchTimer->setInterval(280);
    connect(m_contactSearchTimer, SIGNAL(timeout()), this, SLOT(onContactSearchTimeout()));

    {
        QSettings settings("Nhatu3rn", "Messenger10");
        m_outboxQueue = settings.value("outbox/queue").toList();
        m_appLockPinHash = settings.value("security/pinHash").toString();
        m_appLockAutoSeconds = settings.value("security/autoLockSec", 60).toInt();
        m_appLockEnabled = !m_appLockPinHash.isEmpty();
        m_appLocked = m_appLockEnabled;
        m_vibrateOnRing = settings.value("call/vibrateOnRing", true).toBool();
    }

    m_darkPageBg = "#000000";

    {
        bb::ApplicationInfo appInfo;
        m_appVersion = appInfo.version().trimmed();
        if (m_appVersion.isEmpty()) {
            m_appVersion = "0.1.1";
        }
        bb::device::HardwareInfo hwInfo;
        m_deviceModel = hwInfo.modelName().trimmed();
        if (m_deviceModel.isEmpty()) {
            m_deviceModel = "BlackBerry 10";
        }
    }

    m_lightMode = settings.value("ui/lightMode", false).toBool();
    m_compactMode = settings.value("ui/compactMode", false).toBool();
    m_bbmStyle = settings.value("ui/bbmStyle", false).toBool();
    m_showNicknames = settings.value("ui/showNicknames", true).toBool();
    m_compressImages = settings.value("ui/compressImages", false).toBool();
    m_activeStatusVisible = settings.value("ui/activeStatusVisible", true).toBool();
    m_sendReadReceipts = settings.value("ui/sendReadReceipts", true).toBool();
    m_fontSizeLevel = qBound(0, settings.value("ui/fontSizeLevel", 1).toInt(), 4);
    m_menuFontSizeLevel = qBound(0, settings.value("ui/menuFontSizeLevel", 1).toInt(), 4);
    const QString savedLang = settings.value("ui/language").toString();
    m_language = normalizeLanguageCode(savedLang.isEmpty() ? QLocale::system().name() : savedLang);
    m_i18n = buildI18nMap(m_language);
    m_mutedThreads = QSet<QString>::fromList(settings.value("ui/mutedThreads").toStringList());
    m_archivedThreads = QSet<QString>::fromList(settings.value("ui/archivedThreads").toStringList());
    m_pinnedThreads = QSet<QString>::fromList(settings.value("ui/pinnedThreads").toStringList());
    {
        const QVariantMap draftMap = settings.value("ui/drafts").toMap();
        for (QVariantMap::const_iterator it = draftMap.constBegin(); it != draftMap.constEnd(); ++it) {
            const QString val = it.value().toString();
            if (!it.key().isEmpty() && !val.trimmed().isEmpty()) {
                m_drafts.insert(it.key(), val);
            }
        }
    }
    if (m_lightMode) {
        applyTheme();
    }

    if (Application::instance()) {
        connect(Application::instance(), SIGNAL(fullscreen()), this, SLOT(onAppFullscreen()));
        connect(Application::instance(), SIGNAL(thumbnail()), this, SLOT(onAppBackgrounded()));
        connect(Application::instance(), SIGNAL(invisible()), this, SLOT(onAppBackgrounded()));
        connect(Application::instance(), SIGNAL(asleep()), this, SLOT(onAppAsleep()));
        connect(Application::instance(), SIGNAL(awake()), this, SLOT(onAppAwake()));
    }
    connect(m_homeScreen, SIGNAL(lockStateChanged(bb::platform::DeviceLockState::Type)),
            this, SLOT(onDeviceLockStateChanged(bb::platform::DeviceLockState::Type)));
    if (m_callAudio) {
        m_callAudio->setPassportHeadroom(m_isPassport);
    }
    QSettings("Nhatu3rn", "Messenger10").setValue("device/is_passport", m_isPassport);
    m_bbmSwitchTimeoutTimer->setSingleShot(true);
    m_bbmSwitchTimeoutTimer->setInterval(8000);
    connect(m_bbmSwitchTimeoutTimer, SIGNAL(timeout()), this, SLOT(completeBbmStyleSwitch()));
    connect(m_invoke, SIGNAL(invoked(const bb::system::InvokeRequest &)), this, SLOT(onInvoked(const bb::system::InvokeRequest &)));
    connect(m_invoke, SIGNAL(childCardDone(const bb::system::CardDoneMessage &)), this, SLOT(onChildCardDone(const bb::system::CardDoneMessage &)));
    connect(m_callVideo, SIGNAL(frameReady()), this, SLOT(onRemoteVideoFrameReady()));
    connect(m_callVideo, SIGNAL(localFrameReady()), this, SLOT(onLocalVideoFrameReady()));

    acquireUiAliveLock();
    acquireUiForegroundLock();
    probeHealth();
    m_healthTimer->start();
    {
        const QString vfPath = QDir::homePath() + "/lockcall_open_video.txt";
        if (QFile::exists(vfPath)) {
            QFile::remove(vfPath);
            m_pendingCallVideo = true;
        }
    }
    QTimer::singleShot(0, this, SLOT(deferredStartupInit()));
}

void Backend::deferredStartupInit()
{
    if (m_shuttingDown) {
        return;
    }
    if (!isHeadlessRunning()) {
        invokeHeadlessStart();
    }
    m_hub->init();
}

Backend::~Backend()
{
    shutdown();
}

void Backend::shutdown()
{
    if (m_shuttingDown) {
        return;
    }
    m_shuttingDown = true;
    updateCallProximity();
    updateCallScreenIdleMode();
    m_healthTimer->stop();
    m_threadsRefreshTimer->stop();
    m_threadsRebuildTimer->stop();
    m_messagesRebuildTimer->stop();
    m_globalSearchTimer->stop();
    if (m_remoteVideoIdleTimer) {
        m_remoteVideoIdleTimer->stop();
    }
    if (m_draftSaveTimer->isActive()) {
        m_draftSaveTimer->stop();
        flushDrafts();
    }
    if (m_nativeReply) {
        m_nativeReply->abort();
        m_nativeReply = 0;
    }
    if (m_nativeCancelReply) {
        m_nativeCancelReply->abort();
        m_nativeCancelReply = 0;
    }
    releaseUiForegroundLock();
    releaseUiAliveLock();
    dismissIncomingCallDialog();
    cancelVoiceRecord();
    stopLiveLocation();
    stopCallMedia();
    if (!m_callState.isEmpty()) {
        sendSyncLoopbackHangup();
        m_callState.clear();
    }
    if (m_eventsReply) {
        m_eventsReply->abort();
        m_eventsReply = 0;
    }
    bool stoppedLocalDaemon = false;
    if (m_daemon && m_daemon->state() != QProcess::NotRunning) {
        stoppedLocalDaemon = true;
        m_daemon->terminate();
        if (!m_daemon->waitForFinished(1500)) {
            m_daemon->kill();
            m_daemon->waitForFinished(500);
        }
    }
    if (stoppedLocalDaemon && !isHeadlessRunning()) {
        invokeHeadlessStart();
    }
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

void Backend::startDaemon()
{
    const QString appDir = QCoreApplication::applicationDirPath();
    const QString curDir = QDir::currentPath();

    m_daemonExePath = firstExistingPath(QStringList()
        << (curDir + "/app/native/messenger-daemon")
        << QString("app/native/messenger-daemon")
        << (appDir + "/messenger-daemon"));

    const QString certPath = firstExistingPath(QStringList()
        << (curDir + "/app/native/assets/cacert.pem")
        << QString("app/native/assets/cacert.pem")
        << (appDir + "/assets/cacert.pem"));

    const QFileInfo exeInfo(m_daemonExePath);
    qDebug() << "Starting daemon:" << m_daemonExePath
             << "exists=" << exeInfo.exists()
             << "exec=" << exeInfo.isExecutable();

    QProcessEnvironment env = QProcessEnvironment::systemEnvironment();
    env.insert("SSL_CERT_FILE", certPath);
    env.insert("GOMEMLIMIT", "85MiB");
    env.insert("GOGC", "25");
    m_daemon->setProcessEnvironment(env);

    QStringList args;
    args << "-addr" << "127.0.0.1:18080" << "-data" << (QDir::homePath() + "/messenger-data");
    m_daemon->setProcessChannelMode(QProcess::MergedChannels);
    invalidateDaemonAuthToken();
    m_daemon->start(m_daemonExePath, args);
}

void Backend::onDaemonOutput()
{
    if (!m_daemon) {
        return;
    }
    QByteArray out = m_daemon->readAllStandardOutput();
    if (!out.isEmpty()) {
        qDebug() << "[daemon]" << QString::fromUtf8(out).trimmed();
    }
}

void Backend::onDaemonError(QProcess::ProcessError err)
{
    const QFileInfo fi(m_daemonExePath);
    const QStringList entries = QDir(QDir::currentPath() + "/app/native")
        .entryList(QDir::NoDotAndDotDot | QDir::AllEntries);
    qWarning() << "Daemon process error:" << err << m_daemon->errorString()
               << m_daemonExePath << "exists=" << fi.exists()
               << "exec=" << fi.isExecutable() << "size=" << fi.size()
               << "dir=" << entries;
    m_statusText = QString("Daemon failed to start (%1)").arg(m_daemon->errorString());
    emit stateChanged();
}

void Backend::onDaemonFinished(int exitCode, QProcess::ExitStatus exitStatus)
{
    if (m_shuttingDown) {
        return;
    }
    if (isHeadlessRunning()) {
        qDebug() << "Local fallback daemon exited (" << exitCode << "); headless is running, resuming health probe";
        m_healthMissCount = 0;
        if (!m_daemonReady && m_healthTimer && !m_healthTimer->isActive()) {
            m_healthTimer->start();
        }
        return;
    }
    qWarning() << "Daemon exited unexpectedly:" << exitCode << exitStatus;
    m_daemonReady = false;
    m_connected = false;
    m_statusText = QString("Daemon stopped (code %1)").arg(exitCode);
    emit stateChanged();
}

bool Backend::daemonReady() const { return m_daemonReady; }
bool Backend::loggedIn() const { return m_loggedIn; }
bool Backend::connected() const { return m_connected; }
bool Backend::e2eeConnected() const { return m_e2eeConnected; }
QString Backend::e2eeStatus() const { return m_e2eeStatus; }
bool Backend::historyEnrolled() const { return m_historyEnrolled; }
QString Backend::historyStatus() const { return m_historyStatus; }
QString Backend::pinError() const { return m_pinError; }
bool Backend::pinBusy() const { return m_pinBusy; }
bool Backend::messagePopupVisible() const { return m_messagePopupVisible; }
QString Backend::messagePopupTitle() const { return m_messagePopupTitle; }
QString Backend::messagePopupBody() const { return m_messagePopupBody; }
QString Backend::messagePopupThreadId() const { return m_messagePopupThreadId; }
bool Backend::busy() const { return m_busy; }
QString Backend::userName() const { return m_userName; }
QString Backend::userId() const { return m_userId; }
QString Backend::userUsername() const { return m_userUsername; }
QString Backend::userEmail() const { return m_userEmail; }
QString Backend::userAvatarUrl() const { return resolveAvatarUri(m_userAvatarUrl, m_bbmStyle); }
QString Backend::userInitials() const { return m_userInitials; }
QString Backend::appVersion() const { return m_appVersion; }
QString Backend::deviceModel() const { return m_deviceModel; }
bool Backend::updateChecking() const { return m_updateChecking; }
bool Backend::updateAvailable() const { return m_updateAvailable; }
bool Backend::updateBannerVisible() const { return m_updateAvailable && !m_updateVersion.isEmpty() && m_updateVersion != m_dismissedUpdateVersion; }
QString Backend::updateVersion() const { return m_updateVersion; }
QString Backend::updateChangelog() const { return m_updateChangelog; }
QString Backend::updateChangelogHtml() const { return m_updateChangelogHtml; }
QString Backend::updateReleaseUrl() const { return m_updateReleaseUrl; }
bool Backend::updateDownloading() const { return m_updateDownloading; }
int Backend::updateProgress() const { return m_updateProgress; }
QString Backend::updateDownloadedPath() const { return m_updateDownloadedPath; }
QString Backend::updateStatusText() const { return m_updateStatusText; }
QString Backend::statusText() const { return m_statusText; }
QString Backend::lastError() const { return m_lastError; }
QString Backend::activeThreadId() const { return m_activeThreadId; }
QString Backend::activeThreadName() const { return m_activeThreadName; }
QString Backend::activeThreadAvatarUrl() const { return resolveAvatarUri(m_activeThreadAvatarUrl, m_bbmStyle); }
QString Backend::activeThreadInitials() const { return m_activeThreadInitials; }
QString Backend::activeThreadAvatarBg() const { return m_activeThreadAvatarBg; }
bool Backend::activeThreadOnline() const { return m_activeThreadOnline; }
QString Backend::activeThreadTypingText() const { return m_activeThreadTypingText; }

QString Backend::activeThreadStatusText() const
{
    if (!m_activeThreadTypingText.isEmpty()) {
        return m_activeThreadTypingText;
    }
    if (!m_activeThreadCanCall) {
        return trKey("groupChatLabel");
    }
    if (m_activeThreadOnline) {
        return trKey("activeNow");
    }
    if (m_activeThreadLastActiveMs > 0) {
        qint64 diffSec = (QDateTime::currentMSecsSinceEpoch() - m_activeThreadLastActiveMs) / 1000;
        if (diffSec < 60) {
            return trKey("activeJustNow");
        }
        if (diffSec < 3600) {
            return trKey("activeMinAgo").arg(diffSec / 60);
        }
        if (diffSec < 86400) {
            return trKey("activeHourAgo").arg(diffSec / 3600);
        }
        if (diffSec < 7 * 86400) {
            return trKey("activeDayAgo").arg(diffSec / 86400);
        }
        return trKey("lastSeenFmt").arg(QDateTime::fromMSecsSinceEpoch(m_activeThreadLastActiveMs).toString("dd/MM"));
    }
    return "Messenger";
}
bool Backend::activeThreadEncrypted() const { return m_activeThreadEncrypted; }
bool Backend::activeThreadCanCall() const { return m_activeThreadCanCall; }
bool Backend::activeThreadMuted() const
{
    return !m_activeThreadId.isEmpty() && m_mutedThreads.contains(m_activeThreadId);
}

bool Backend::activeThreadPinned() const
{
    return !m_activeThreadId.isEmpty() && m_pinnedThreads.contains(m_activeThreadId);
}

bool Backend::activeThreadArchived() const
{
    return !m_activeThreadId.isEmpty() && m_archivedThreads.contains(m_activeThreadId);
}

bool Backend::activeThreadIsGroup() const
{
    return m_activeThreadIsGroup;
}

bool Backend::activeThreadIsRequest() const
{
    return m_activeThreadIsRequest;
}

QVariantList Backend::activeThreadParticipants() const
{
    return m_activeThreadParticipants;
}

QString Backend::activeThreadPinnedId() const
{
    return m_activeThreadPinnedId;
}

QString Backend::activeThreadPinnedText() const
{
    return m_activeThreadPinnedText;
}

QString Backend::activeThreadPinnedSender() const
{
    return m_activeThreadPinnedSender;
}

QString Backend::activeThreadCustomEmoji() const
{
    const QString ce = m_activeThreadCustomEmoji.trimmed();
    return ce.isEmpty() ? QString::fromUtf8("\xF0\x9F\x91\x8D") : ce;
}

bool Backend::activeThreadHasCustomEmoji() const
{
    const QString ce = m_activeThreadCustomEmoji.trimmed();
    return !ce.isEmpty() && ce != QString::fromUtf8("\xF0\x9F\x91\x8D");
}

QString Backend::activeThreadInviteLink() const
{
    return m_activeThreadInviteLink;
}

QString Backend::activeThreadDescription() const
{
    return m_activeThreadDescription;
}

int Backend::activeThreadMemberCount() const
{
    return m_activeThreadMemberCount;
}

bool Backend::activeThreadIsCommunity() const
{
    return m_activeThreadIsCommunity;
}

QString Backend::activeThreadDisappearingText() const
{
    if (m_activeThreadDisappearingTtl <= 0) {
        return QString();
    }
    if (m_activeThreadDisappearingTtl >= 86400) {
        const qint64 days = m_activeThreadDisappearingTtl / 86400;
        return trKey("disappearingMessages") + QString(" · %1d").arg(days);
    }
    if (m_activeThreadDisappearingTtl >= 3600) {
        const qint64 hrs = m_activeThreadDisappearingTtl / 3600;
        return trKey("disappearingMessages") + QString(" · %1h").arg(hrs);
    }
    const qint64 mins = qMax<qint64>(1, m_activeThreadDisappearingTtl / 60);
    return trKey("disappearingMessages") + QString(" · %1m").arg(mins);
}

QString Backend::activeThreadAccentColor() const
{
    if (!m_activeThreadId.isEmpty() && m_threadAccentColors.contains(m_activeThreadId)) {
        return m_threadAccentColors.value(m_activeThreadId);
    }
    if (m_activeThreadThemeFbid > 0) {
        static const char *const kPalette[] = {
            "#0084FF", "#7C3AED", "#E11D48", "#10B981", "#F59E0B", "#0EA5E9"
        };
        return QLatin1String(kPalette[qAbs(m_activeThreadThemeFbid) % 6]);
    }
    return QString("#0084FF");
}

QString Backend::highlightedMessageId() const
{
    return m_highlightedMessageId;
}

static QString resolveEmojiAssetUrl(const QString &emoji)
{
    const QString trimmed = emoji.trimmed();
    if (trimmed.isEmpty()) {
        return QString();
    }
    QStringList hexParts;
    const int n = trimmed.length();
    for (int i = 0; i < n; ++i) {
        const ushort c = trimmed.at(i).unicode();
        uint cp = c;
        if (c >= 0xD800 && c <= 0xDBFF && i + 1 < n) {
            const ushort c2 = trimmed.at(i + 1).unicode();
            if (c2 >= 0xDC00 && c2 <= 0xDFFF) {
                cp = 0x10000U + (((uint)(c - 0xD800) << 10) | (uint)(c2 - 0xDC00));
                ++i;
            }
        }
        if (cp == 0xFE0FU || cp == 0x200DU) {
            continue;
        }
        hexParts.append(QString::number(cp, 16).toLower());
    }
    if (hexParts.isEmpty()) {
        return QString();
    }
    const QString key = hexParts.join("_");
    if (QFile::exists(QString("app/native/assets/emoji/%1.png").arg(key))) {
        return QString("asset:///emoji/%1.png").arg(key);
    }
    if (hexParts.size() > 1 && QFile::exists(QString("app/native/assets/emoji/%1.png").arg(hexParts.first()))) {
        return QString("asset:///emoji/%1.png").arg(hexParts.first());
    }
    return QString();
}

QString Backend::emojiAssetUrl(const QString &emoji) const
{
    return resolveEmojiAssetUrl(emoji);
}

void Backend::setThreadAccentColor(const QString &threadId, const QString &hexColor)
{
    const QString tid = threadId.trimmed();
    const QString hex = hexColor.trimmed();
    if (tid.isEmpty() || !hex.startsWith("#")) {
        return;
    }
    m_threadAccentColors.insert(tid, hex);
    QSettings settings("Nhatu3rn", "Messenger10");
    QVariantMap out;
    for (QHash<QString, QString>::const_iterator it = m_threadAccentColors.constBegin(); it != m_threadAccentColors.constEnd(); ++it) {
        out.insert(it.key(), it.value());
    }
    settings.setValue("ui/threadThemeColors", out);
    settings.sync();
    if (tid == m_activeThreadId) {
        emit activeThreadChanged();
    }
}

int Backend::findMessageRowIndex(const QString &messageId)
{
    const QString target = messageId.trimmed();
    if (target.isEmpty() || !m_messagesModel) {
        return -1;
    }
    for (int i = 0; i < m_messagesModel->size(); ++i) {
        const QVariantMap row = m_messagesModel->value(i).toMap();
        if (row.value("id").toString() == target) {
            m_highlightedMessageId = target;
            emit highlightedMessageChanged();
            m_highlightTimer->start();
            return i;
        }
    }

    // A matching system message can be hidden in a collapsed run.
    QString runKey;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        const QVariantMap &row = m_rawMessages.at(i);
        const QString id = row.value("id").toString();
        if (row.value("kind").toString() != QLatin1String("system")) {
            runKey.clear();
        } else if (runKey.isEmpty()) {
            runKey = id;
        }
        if (id == target && !runKey.isEmpty() && !m_expandedSystemRuns.contains(runKey)) {
            expandSystemRun(runKey);
            return findMessageRowIndex(target);
        }
    }
    return -1;
}

void Backend::onHighlightTimeout()
{
    if (!m_highlightedMessageId.isEmpty()) {
        m_highlightedMessageId.clear();
        emit highlightedMessageChanged();
    }
}

QString Backend::activeThreadMediaSummary() const
{
    int photos = 0;
    int files = 0;
    int links = 0;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        const QVariantMap &msg = m_rawMessages.at(i);
        if (!msg.value("image_url").toString().isEmpty()) {
            ++photos;
        }
        const QString kind = msg.value("kind").toString();
        if (!msg.value("file_name").toString().isEmpty()
            || !msg.value("file_path").toString().isEmpty()
            || kind == "file") {
            ++files;
        }
        if (!msg.value("link_url").toString().isEmpty()) {
            ++links;
        }
    }
    QStringList parts;
    if (photos > 0) {
        parts << QString("%1 photo%2").arg(photos).arg(photos == 1 ? "" : "s");
    }
    if (files > 0) {
        parts << QString("%1 file%2").arg(files).arg(files == 1 ? "" : "s");
    }
    if (links > 0) {
        parts << QString("%1 link%2").arg(links).arg(links == 1 ? "" : "s");
    }
    return parts.isEmpty() ? trKey("noSharedMedia") : parts.join(" · ");
}

void Backend::toggleActiveThreadMuted()
{
    if (m_activeThreadId.isEmpty()) {
        return;
    }
    muteActiveThread(activeThreadMuted() ? 0 : -1);
}

void Backend::muteActiveThread(int durationMinutes)
{
    if (m_activeThreadId.isEmpty()) {
        return;
    }
    const bool muting = (durationMinutes != 0);
    if (muting) {
        m_mutedThreads.insert(m_activeThreadId);
    } else {
        m_mutedThreads.remove(m_activeThreadId);
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/mutedThreads", QStringList(m_mutedThreads.toList()));
    settings.sync();
    emit activeThreadChanged();

    qint64 expireMs = 0;
    if (durationMinutes < 0) {
        expireMs = -1;
    } else if (durationMinutes > 0) {
        expireMs = QDateTime::currentMSecsSinceEpoch() + static_cast<qint64>(durationMinutes) * 60LL * 1000LL;
    }
    if (m_loggedIn && m_daemonReady) {
        QVariantMap body;
        body.insert("expire_ms", expireMs);
        QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/mute", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
    emit toast(trKey(muting ? "toastMuted" : "toastUnmuted"));
}

void Backend::toggleActiveThreadPinned()
{
    if (!m_activeThreadId.isEmpty()) {
        togglePinThread(m_activeThreadId);
    }
}

void Backend::toggleActiveThreadArchived()
{
    if (!m_activeThreadId.isEmpty()) {
        toggleArchiveThread(m_activeThreadId);
    }
}

void Backend::openActiveThreadProfile()
{
    if (m_activeThreadId.isEmpty() || !m_activeThreadCanCall) {
        return;
    }
    openUrl("https://www.facebook.com/" + m_activeThreadId);
}

static bool isSharedPhoto(const QVariantMap &msg)
{
    return !msg.value("is_video").toBool() && !msg.value("image_url").toString().isEmpty();
}

QStringList Backend::activeThreadPhotoUrls(int limit) const
{
    QStringList urls;
    QSet<QString> seen;
    foreach (const QVariantMap &msg, m_rawMessages) {
        if (!isSharedPhoto(msg) || msg.value("media_sending").toBool() || msg.value("send_failed").toBool()
            || msg.value("kind").toString() == QLatin1String("unsent"))
            continue;
        const QString url = msg.value("image_url").toString();
        if (!seen.contains(url)) {
            seen.insert(url);
            urls.append(url);
            if (limit > 0 && urls.size() == limit)
                break;
        }
    }
    return urls;
}

QVariantMap Backend::activeThreadSharedPage(const QString &category, const QString &beforeTime, const QString &beforeId) const
{
    const int pageSize = 40;
    QVariantMap page;
    QVariantList out;
    const QString cat = category.trimmed().toLower();
    const qint64 before = beforeTime.toLongLong();
    bool hasMore = false;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        const QVariantMap &msg = m_rawMessages.at(i);
        const qint64 timestamp = msg.value("timestamp_ms").toLongLong();
        const QString id = msg.value("id").toString();
        if ((!beforeId.isEmpty() && (timestamp > before || (timestamp == before && id >= beforeId)))
            || msg.value("media_sending").toBool() || msg.value("send_failed").toBool()
            || msg.value("kind").toString() == QLatin1String("unsent")) {
            continue;
        }
        bool match = false;
        if (cat == "photos") {
            match = isSharedPhoto(msg);
        } else if (cat == "files") {
            match = !msg.value("file_name").toString().isEmpty()
                || !msg.value("file_path").toString().isEmpty()
                || msg.value("kind").toString() == "file";
        } else if (cat == "links") {
            match = !msg.value("link_url").toString().isEmpty();
        }
        if (match) {
            if (out.size() == pageSize) {
                hasMore = true;
                break;
            }
            page.insert("beforeTime", QString::number(timestamp));
            page.insert("beforeId", id);
            QVariantMap item;
            item.insert("id", id);
            item.insert("image_url", msg.value("image_url"));
            item.insert("file_path", msg.value("file_path"));
            item.insert("file_name", msg.value("file_name"));
            item.insert("file_mime", msg.value("file_mime"));
            item.insert("is_video", msg.value("is_video"));
            item.insert("file_size_label", msg.value("file_size_label"));
            item.insert("link_url", msg.value("link_url"));
            item.insert("link_title", msg.value("link_title"));
            QString linkImg = msg.value("link_image_url").toString();
            if (linkImg.isEmpty()) {
                linkImg = toFileUri(msg.value("link_image_path").toString());
            }
            item.insert("link_image_url", linkImg);
            item.insert("category", cat);
            item.insert("sender_name", msg.value("is_self").toBool() ? trKey("youWord") : msg.value("sender_name").toString());
            item.insert("timeLabel", msg.value("timeLabel"));
            out.append(item);
        }
    }
    page.insert("items", out);
    page.insert("hasMore", hasMore);
    return page;
}

QVariantMap Backend::searchActiveMessages(const QString &query, const QString &beforeTime, const QString &beforeId) const
{
    const int pageSize = 40;
    QVariantMap page;
    QVariantList results;
    const QString term = query.trimmed();
    if (term.isEmpty()) {
        return page;
    }

    const qint64 before = beforeTime.toLongLong();
    bool hasMore = false;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        const QVariantMap &message = m_rawMessages.at(i);
        const QString id = message.value("id").toString();
        const qint64 timestamp = message.value("timestamp_ms").toLongLong();
        if (id.isEmpty() || message.value("kind").toString() == QLatin1String("unsent")
            || message.value("media_sending").toBool() || message.value("send_failed").toBool()
            || (!beforeId.isEmpty() && (timestamp > before || (timestamp == before && id >= beforeId)))) {
            continue;
        }
        const QString text = message.value("text").toString();
        const QString fileName = message.value("file_name").toString();
        const QString linkTitle = message.value("link_title").toString();
        const QString linkUrl = message.value("link_url").toString();
        const QString sender = message.value("is_self").toBool() ? trKey("youWord") : message.value("sender_name").toString();
        if (!text.contains(term, Qt::CaseInsensitive)
            && !fileName.contains(term, Qt::CaseInsensitive)
            && !linkTitle.contains(term, Qt::CaseInsensitive)
            && !linkUrl.contains(term, Qt::CaseInsensitive)
            && !sender.contains(term, Qt::CaseInsensitive)
            && !message.value("raw_sender_name").toString().contains(term, Qt::CaseInsensitive)) {
            continue;
        }
        if (results.size() == pageSize) {
            hasMore = true;
            break;
        }
        QString snippet = text.trimmed();
        if (snippet.isEmpty()) {
            if (!fileName.isEmpty()) {
                snippet = fileName;
            } else if (!linkTitle.isEmpty()) {
                snippet = linkTitle;
            } else if (!linkUrl.isEmpty()) {
                snippet = linkUrl;
            } else if (!message.value("image_url").toString().isEmpty()) {
                snippet = trKey("attachImage");
            } else {
                snippet = trKey("messageWord");
            }
        }

        QVariantMap item;
        item.insert("id", id);
        item.insert("text", snippet);
        item.insert("sender_name", sender);
        item.insert("timeLabel", formatTimestamp(timestamp, false));
        results.append(item);
        page.insert("beforeTime", QString::number(timestamp));
        page.insert("beforeId", id);
    }
    page.insert("items", results);
    page.insert("hasMore", hasMore);
    return page;
}

void Backend::openSharedFile(const QString &messageId)
{
    foreach (const QVariantMap &msg, m_rawMessages) {
        if (msg.value("id").toString() != messageId)
            continue;
        if (!msg.value("file_path").toString().isEmpty())
            openFile(msg.value("file_path").toString(), msg.value("file_name").toString(), msg.value("file_mime").toString());
        return;
    }
}

bool Backend::hasMoreHistory() const { return m_hasMoreHistory; }
QString Backend::chatError() const { return m_chatError; }
QString Backend::debugLogs() const { return m_debugLogs; }
bool Backend::callActive() const { return !m_callState.isEmpty(); }
QString Backend::callState() const { return m_callState; }
QString Backend::callCallerName() const { return m_callCallerName; }
QString Backend::callCallerAvatarUrl() const { return m_callCallerAvatarUrl; }
QString Backend::callType() const { return m_callType; }
bool Backend::callMuted() const { return m_callMuted; }
bool Backend::callCameraEnabled() const { return m_callCameraEnabled; }
bool Backend::callSpeaker() const { return m_callSpeaker; }
QString Backend::callAudioRoute() const { return CallAudioPlayer::effectiveRouteName(m_callAudioRoute); }
bool Backend::callProximityNear() const { return m_callProximityNear; }
bool Backend::callMinimized() const { return m_callMinimized; }
bb::cascades::Image Backend::remoteVideoImage() const { return m_remoteVideoImage; }
bool Backend::hasRemoteVideo() const { return m_hasRemoteVideo; }
bb::cascades::Image Backend::localVideoImage() const { return m_localVideoImage; }
bool Backend::hasLocalVideo() const { return m_hasLocalVideo; }
bool Backend::lightMode() const { return m_lightMode; }
QString Backend::pageBg() const { return m_lightMode ? QString("#FFFFFF") : m_darkPageBg; }
QString Backend::surfaceBg() const { return m_lightMode ? QString("#F0F2F5") : QString("#111216"); }
QString Backend::dividerColor() const { return m_lightMode ? QString("#D1D5DB") : QString("#1F2129"); }
QString Backend::primaryText() const { return m_lightMode ? QString("#050505") : QString("#FFFFFF"); }
QString Backend::secondaryText() const { return m_lightMode ? QString("#65676B") : QString("#8E929E"); }
QString Backend::incomingBubbleBg() const { return m_lightMode ? QString("#F0F2F5") : QString("#1E1F24"); }
QString Backend::incomingText() const { return m_lightMode ? QString("#050505") : QString("#F3F4F6"); }
QString Backend::incomingSubCardBg() const { return m_lightMode ? QString("#E4E6EB") : QString("#141519"); }
QString Backend::incomingLinkColor() const { return m_lightMode ? QString("#0066CC") : QString("#64D2FF"); }
QString Backend::composerBarBg() const { return m_lightMode ? QString("#F7F8FA") : QString("#08090C"); }
QString Backend::composerPillBg() const { return m_lightMode ? QString("#F0F2F5") : QString("#181920"); }
QString Backend::replyToId() const { return m_replyToId; }
QString Backend::replyToSender() const { return m_replyToSender; }
QString Backend::replyToText() const { return m_replyToText; }
QString Backend::pendingShareText() const { return m_pendingShareText; }
QString Backend::pendingSharePath() const { return m_pendingSharePath; }
QString Backend::pendingShareLabel() const { return m_pendingShareLabel; }
bool Backend::voiceRecording() const { return m_voiceRecording; }

QString Backend::voiceDurationText() const
{
    int mins = m_voiceSeconds / 60;
    int secs = m_voiceSeconds % 60;
    return QString("%1:%2").arg(mins).arg(secs, 2, 10, QLatin1Char('0'));
}

bool Backend::voicePreviewReady() const { return m_voicePreviewReady; }
QString Backend::voicePreviewPath() const { return m_voicePreviewReady ? m_voiceFilePath : QString(); }
QString Backend::mediaPreviewPath() const { return m_mediaPreviewPath; }
QString Backend::mediaPreviewUrl() const { return toFileUri(m_mediaPreviewPath); }
bool Backend::mediaPreviewBusy() const { return m_mediaPreviewBusy; }
bool Backend::liveLocationActive() const { return m_liveLocationActive; }

QString Backend::liveLocationRemainingText() const
{
    if (!m_liveLocationActive) {
        return QString();
    }
    const qint64 remMs = m_liveLocationEndMs - QDateTime::currentMSecsSinceEpoch();
    int mins = remMs > 0 ? static_cast<int>((remMs + 59999) / 60000) : 1;
    if (mins < 1) {
        mins = 1;
    }
    return trKey("liveLocationActivePrefix") + QString::number(mins) + "m";
}

void Backend::applyTheme()
{
    Application::instance()->themeSupport()->setVisualStyleAndPrimaryColor(
        (m_lightMode && !m_bbmStyle) ? VisualStyle::Bright : VisualStyle::Dark,
        Color::fromARGB(0xff0084ff),
        Color::fromARGB(0xff0066cc));
}

void Backend::setLightMode(bool on)
{
    if (m_lightMode == on) {
        return;
    }
    m_lightMode = on;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/lightMode", m_lightMode);
    settings.sync();
    applyTheme();
    if (!m_rawMessages.isEmpty()) {
        rebuildMessagesModel();
    }
    emit themeChanged();
}

void Backend::toggleLightMode()
{
    setLightMode(!m_lightMode);
}

bool Backend::compactMode() const
{
    return m_compactMode;
}

void Backend::setCompactMode(bool on)
{
    if (m_compactMode == on) {
        return;
    }
    m_compactMode = on;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/compactMode", m_compactMode);
    settings.sync();
    emit compactModeChanged();
}

void Backend::toggleCompactMode()
{
    setCompactMode(!m_compactMode);
    emit toast(m_compactMode ? trKey("toastCompactMode") : trKey("toastStandardView"));
}

bool Backend::bbmStyle() const
{
    return m_bbmStyle;
}

bool Backend::bbmSwitching() const
{
    return m_bbmSwitching;
}

bool Backend::isPassport() const
{
    return m_isPassport;
}

void Backend::requestBbmStyleSwitch(bool on)
{
    if (m_bbmSwitching || m_bbmStyle == on) {
        return;
    }
    m_bbmSwitching = true;
    m_bbmTargetStyle = on;
    emit bbmSwitchingChanged();

    if (!m_loggedIn || !m_daemonReady) {
        m_bbmSwitchTimeoutTimer->start(150);
        return;
    }
    m_bbmSwitchTimeoutTimer->start(8000);
    if (!m_threadsRefreshing) {
        doRefreshThreads();
    }
}

void Backend::completeBbmStyleSwitch()
{
    if (!m_bbmSwitching) {
        return;
    }
    m_bbmSwitchTimeoutTimer->stop();
    const bool target = m_bbmTargetStyle;
    m_bbmSwitching = false;
    setBbmStyle(target);
    emit bbmSwitchingChanged();
}

void Backend::setBbmStyle(bool on)
{
    if (m_bbmStyle == on) {
        return;
    }
    m_bbmStyle = on;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/bbmStyle", m_bbmStyle);
    settings.sync();
    applyTheme();
    if (!m_allThreads.isEmpty()) {
        rebuildThreadsModel();
    }
    if (!m_rawMessages.isEmpty()) {
        rebuildMessagesModel();
    }
    emit stateChanged();
    emit activeThreadChanged();
    emit bbmStyleChanged();
}

bool Backend::showNicknames() const
{
    return m_showNicknames;
}

void Backend::setShowNicknames(bool on)
{
    if (m_showNicknames == on) {
        return;
    }
    m_showNicknames = on;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/showNicknames", m_showNicknames);
    settings.sync();
    emit showNicknamesChanged();
    rebuildThreadsModel();
    if (!m_activeThreadId.isEmpty()) {
        for (int i = 0; i < m_allThreads.size(); ++i) {
            const QVariantMap item = m_allThreads.at(i).toMap();
            if (item.value("id").toString() == m_activeThreadId) {
                const QString rawName = item.value("raw_name").toString();
                const QString peerNick = item.value("peer_nickname").toString().trimmed();
                const QString dispName = (m_showNicknames && !peerNick.isEmpty()) ? peerNick : rawName;
                if (!dispName.isEmpty() && dispName != m_activeThreadName) {
                    m_activeThreadName = dispName;
                    emit activeThreadChanged();
                }
                break;
            }
        }
    }
    if (!m_rawMessages.isEmpty()) {
        rebuildMessagesModel();
    }
}

int Backend::fontSizeLevel() const
{
    return m_fontSizeLevel;
}

int Backend::fontPercentForLevel(int level) const
{
    static const int kFontPercents[] = {85, 100, 115, 130, 145};
    return kFontPercents[qBound(0, level, 4)];
}

int Backend::messageFontPercent() const
{
    return fontPercentForLevel(m_fontSizeLevel);
}

int Backend::menuFontSizeLevel() const
{
    return m_menuFontSizeLevel;
}

int Backend::menuFontPercent() const
{
    return fontPercentForLevel(m_menuFontSizeLevel);
}

void Backend::setFontSizeLevel(int level)
{
    const int clamped = qBound(0, level, 4);
    if (m_fontSizeLevel == clamped) {
        return;
    }
    m_fontSizeLevel = clamped;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/fontSizeLevel", m_fontSizeLevel);
    settings.sync();
    emit fontSizeLevelChanged();
}

void Backend::setMenuFontSizeLevel(int level)
{
    const int clamped = qBound(0, level, 4);
    if (m_menuFontSizeLevel == clamped) {
        return;
    }
    m_menuFontSizeLevel = clamped;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/menuFontSizeLevel", m_menuFontSizeLevel);
    settings.sync();
    emit menuFontSizeLevelChanged();
}

bool Backend::showArchived() const
{
    return m_showArchived;
}

int Backend::archivedCount() const
{
    return m_archivedThreads.size();
}

void Backend::setShowArchived(bool on)
{
    if (m_showArchived == on) {
        return;
    }
    m_showArchived = on;
    if (on && m_showRequests) {
        m_showRequests = false;
        emit requestsChanged();
    }
    if (on && m_showUnreadOnly) {
        m_showUnreadOnly = false;
        emit unreadFilterChanged();
    }
    emit archivedChanged();
    rebuildThreadsModel();
}

bool Backend::showRequests() const
{
    return m_showRequests;
}

int Backend::requestsCount() const
{
    return m_requestsCount;
}

void Backend::setShowRequests(bool on)
{
    if (m_showRequests == on) {
        return;
    }
    m_showRequests = on;
    if (on && m_showArchived) {
        m_showArchived = false;
        emit archivedChanged();
    }
    if (on && m_showUnreadOnly) {
        m_showUnreadOnly = false;
        emit unreadFilterChanged();
    }
    emit requestsChanged();
    rebuildThreadsModel();
}

bool Backend::showUnreadOnly() const
{
    return m_showUnreadOnly;
}

QVariantList Backend::onlineThreads() const
{
    return m_onlineThreads;
}

QVariantList Backend::callHistory() const
{
    return m_callHistory;
}

QVariantList Backend::savedAccounts() const
{
    return m_savedAccounts;
}

QString Backend::giphyApiKey() const
{
    return m_giphyApiKey;
}

QVariantList Backend::gifResults() const
{
    return m_gifResults;
}

bool Backend::gifLoading() const
{
    return m_gifLoading;
}

QString Backend::gifError() const
{
    return m_gifError;
}

QVariantList Backend::stickerResults() const
{
    return m_stickerResults;
}

bool Backend::stickerLoading() const
{
    return m_stickerLoading;
}

QString Backend::stickerError() const
{
    return m_stickerError;
}

void Backend::setGiphyApiKey(const QString &key)
{
    const QString clean = key.trimmed();
    if (clean == m_giphyApiKey) {
        return;
    }
    m_giphyApiKey = clean;
    QSettings settings("Nhatu3rn", "Messenger10");
    if (clean.isEmpty()) {
        settings.remove("ui/giphyApiKey");
    } else {
        settings.setValue("ui/giphyApiKey", clean);
    }
    settings.sync();
    emit giphyChanged();
    emit toast(trKey("done"));
}

void Backend::searchGifs(const QString &query)
{
    startGiphySearch("/gifs", query, false);
}

void Backend::searchStickers(const QString &query)
{
    startGiphySearch("/stickers", query, true);
}

void Backend::startGiphySearch(const QString &endpoint, const QString &query, bool isSticker)
{
    if (!m_daemonReady) {
        return;
    }
    QNetworkReply *&slot = isSticker ? m_stickerReply : m_gifReply;
    if (slot) {
        slot->abort();
        slot = 0;
    }
    if (isSticker) {
        m_stickerLoading = true;
        m_stickerError.clear();
        emit stickerResultsChanged();
    } else {
        m_gifLoading = true;
        m_gifError.clear();
        emit gifResultsChanged();
    }

    const QString q = query.trimmed();
    QString path = endpoint + "?limit=18";
    if (!q.isEmpty()) {
        path += "&q=" + QString::fromUtf8(QUrl::toPercentEncoding(q));
    }
    QNetworkRequest req(QUrl(m_baseUrl + path));
    const QByteArray tok = readDaemonAuthToken();
    if (!tok.isEmpty()) {
        req.setRawHeader("X-MessengerX-Token", tok);
    }
    if (!m_giphyApiKey.isEmpty()) {
        req.setRawHeader("X-Giphy-Key", m_giphyApiKey.toUtf8());
    }
    slot = m_nam->get(req);
    connect(slot, SIGNAL(finished()), this, isSticker ? SLOT(onStickersFinished()) : SLOT(onGifsFinished()));
}

void Backend::onGifsFinished()
{
    finishGiphySearch(qobject_cast<QNetworkReply *>(sender()), false);
}

void Backend::onStickersFinished()
{
    finishGiphySearch(qobject_cast<QNetworkReply *>(sender()), true);
}

void Backend::finishGiphySearch(QNetworkReply *reply, bool isSticker)
{
    if (!reply) {
        return;
    }
    QNetworkReply *&slot = isSticker ? m_stickerReply : m_gifReply;
    const bool isCurrent = (reply == slot);
    if (isCurrent) {
        slot = 0;
    }
    reply->deleteLater();
    if (!isCurrent) {
        return;
    }
    if (isSticker) {
        m_stickerLoading = false;
    } else {
        m_gifLoading = false;
    }

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    QVariantList &results = isSticker ? m_stickerResults : m_gifResults;
    QString &errField = isSticker ? m_stickerError : m_gifError;
    if (!v.isValid() || v.type() != QVariant::Map) {
        results.clear();
        if (err.contains("not configured", Qt::CaseInsensitive)
            || reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() == 400) {
            errField = trKey("giphyNoKeyHint");
        } else {
            errField = err.isEmpty() ? trKey("searchFailed") : err;
        }
        if (isSticker) {
            emit stickerResultsChanged();
        } else {
            emit gifResultsChanged();
        }
        return;
    }
    const QVariantList rawList = v.toMap().value("gifs").toList();
    QVariantList out;
    for (int i = 0; i < rawList.size(); ++i) {
        const QVariantMap g = rawList.at(i).toMap();
        const QString prevUri = toFileUri(g.value("preview_path").toString());
        const QString gifUrl = g.value("gif_url").toString().trimmed();
        if (prevUri.isEmpty() || gifUrl.isEmpty()) {
            continue;
        }
        QVariantMap row;
        row.insert("id", g.value("id").toString());
        row.insert("title", g.value("title").toString());
        row.insert("preview_url", prevUri);
        row.insert("gif_url", gifUrl);
        out.append(row);
    }
    results = out;
    errField.clear();
    if (isSticker) {
        emit stickerResultsChanged();
    } else {
        emit gifResultsChanged();
    }
}

void Backend::sendGif(const QString &gifUrl)
{
    const QString url = gifUrl.trimmed();
    if (url.isEmpty() || m_activeThreadId.isEmpty() || !m_loggedIn) {
        return;
    }
    setBusy(true);
    m_chatError.clear();
    emit activeThreadChanged();
    QVariantMap body;
    body.insert("gif_url", url);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/send-gif", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onSendGifFinished()));
}

void Backend::onSendGifFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        m_chatError = trKey("toastSendFailed");
        emit activeThreadChanged();
        emit toast(m_chatError);
        return;
    }
    clearReplyTarget();
    appendOrPrependMessage(v.toMap(), true);
    emit messageSent();
}

void Backend::fetchCallHistory()
{
    if (!m_daemonReady || !m_loggedIn) {
        return;
    }
    QNetworkReply *reply = getRequest("/calls?limit=50");
    connect(reply, SIGNAL(finished()), this, SLOT(onCallHistoryFinished()));
}

void Backend::onCallHistoryFinished()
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
    const QVariantList rawCalls = v.toMap().value("calls").toList();
    QVariantList out;
    for (int i = 0; i < rawCalls.size(); ++i) {
        const QVariantMap c = rawCalls.at(i).toMap();
        QVariantMap row;
        const QString tid = QString::number(c.value("thread_id").toLongLong());
        const QString tname = c.value("thread_name").toString().trimmed();
        const qint64 ts = c.value("timestamp_ms").toLongLong();
        row.insert("id", c.value("id").toString());
        row.insert("thread_id", tid);
        row.insert("thread_name", tname.isEmpty() ? tid : tname);
        row.insert("initials", tname.isEmpty() ? QString("?") : tname.left(1).toUpper());
        row.insert("avatar_url", resolveAvatarUri(toFileUri(c.value("avatar_path").toString()), m_bbmStyle));
        row.insert("call_type", c.value("call_type").toString());
        row.insert("call_missed", c.value("call_missed").toBool());
        row.insert("is_self", c.value("is_self").toBool());
        row.insert("encrypted", c.value("encrypted").toBool());
        row.insert("text", c.value("text").toString());
        row.insert("timeLabel", formatTimestamp(ts, true));
        out.append(row);
    }
    m_callHistory = out;
    emit callHistoryChanged();
}

void Backend::startCallToThread(const QString &threadId, const QString &threadName, bool encrypted, const QString &callType)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty()) {
        return;
    }
    const QVariantMap th = findThreadById(tid);
    const QString tname = !threadName.trimmed().isEmpty() ? threadName.trimmed() : th.value("name").toString();
    const bool enc = encrypted || th.value("encrypted").toBool();
    emit openThreadRequested(tid, tname, enc);
    openThread(tid, tname, enc);
    startCall(callType);
}

void Backend::upsertSavedAccount()
{
    if (!m_loggedIn || m_userId.isEmpty() || (m_savedXs.isEmpty() && m_savedRaw.isEmpty())) {
        return;
    }
    QVariantMap entry;
    entry.insert("id", m_userId);
    entry.insert("name", m_userName.isEmpty() ? m_userId : m_userName);
    entry.insert("email", m_userEmail);
    entry.insert("xs", m_savedXs);
    entry.insert("c_user", m_savedCUser);
    entry.insert("datr", m_savedDatr);
    entry.insert("raw", m_savedRaw);

    QVariantList next;
    next.append(entry);
    for (int i = 0; i < m_savedAccounts.size(); ++i) {
        const QVariantMap existing = m_savedAccounts.at(i).toMap();
        if (existing.value("id").toString() != m_userId) {
            next.append(existing);
        }
    }
    while (next.size() > 5) {
        next.removeLast();
    }
    m_savedAccounts = next;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/savedAccounts", m_savedAccounts);
    settings.sync();
    emit savedAccountsChanged();
}

void Backend::switchAccount(const QString &userId)
{
    const QString target = userId.trimmed();
    if (target.isEmpty() || target == m_userId) {
        return;
    }
    for (int i = 0; i < m_savedAccounts.size(); ++i) {
        const QVariantMap acc = m_savedAccounts.at(i).toMap();
        if (acc.value("id").toString() == target) {
            if (acc.value("source").toString() == "daemon"
                || (acc.value("xs").toString().isEmpty() && acc.value("raw").toString().isEmpty())) {
                if (!m_daemonReady) {
                    return;
                }
                setBusy(true);
                QVariantMap body;
                body.insert("user_id", target);
                QNetworkReply *reply = postJson("/accounts/switch", body);
                connect(reply, SIGNAL(finished()), this, SLOT(onSwitchAccountFinished()));
                return;
            }
            loginBundle(
                acc.value("xs").toString(),
                acc.value("c_user").toString(),
                acc.value("datr").toString(),
                acc.value("raw").toString()
            );
            return;
        }
    }
}

void Backend::fetchSavedAccounts()
{
    if (!m_daemonReady) {
        return;
    }
    QNetworkReply *reply = getRequest("/accounts");
    connect(reply, SIGNAL(finished()), this, SLOT(onAccountsFinished()));
}

void Backend::onAccountsFinished()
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
    const QVariantList rawList = v.toMap().value("accounts").toList();
    QVariantList merged;
    QSet<QString> seen;
    for (int i = 0; i < rawList.size(); ++i) {
        const QVariantMap a = rawList.at(i).toMap();
        const QString uid = QString::number(a.value("user_id").toLongLong());
        if (uid.isEmpty() || uid == "0") {
            continue;
        }
        seen.insert(uid);
        QVariantMap entry;
        entry.insert("id", uid);
        const QString nm = a.value("user_name").toString().trimmed();
        entry.insert("name", nm.isEmpty() ? uid : nm);
        entry.insert("email", a.value("user_email").toString());
        entry.insert("source", QString("daemon"));
        merged.append(entry);
    }
    for (int i = 0; i < m_savedAccounts.size(); ++i) {
        const QVariantMap local = m_savedAccounts.at(i).toMap();
        const QString uid = local.value("id").toString();
        if (!uid.isEmpty() && !seen.contains(uid)
            && (!local.value("xs").toString().isEmpty() || !local.value("raw").toString().isEmpty())) {
            seen.insert(uid);
            merged.append(local);
        }
    }
    m_savedAccounts = merged;
    emit savedAccountsChanged();
}

void Backend::onSwitchAccountFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        m_lastError = err.isEmpty() ? trKey("toastLoginFailed") : err;
        emit stateChanged();
        emit toast(m_lastError);
        return;
    }
    closeThread();
    closeCommunity();
    m_allThreads.clear();
    m_threadsModel->clear();
    m_storiesModel->clear();
    m_storiesError.clear();
    m_activeStoryBucket.clear();
    m_activeStoryCards.clear();
    emit storiesChanged();
    emit activeStoryChanged();
    m_lastError.clear();
    applyStatusMap(v.toMap());
    emit loginSucceeded();
    refreshThreads();
    fetchSavedAccounts();
}

void Backend::removeSavedAccount(const QString &userId)
{
    const QString target = userId.trimmed();
    if (target.isEmpty()) {
        return;
    }
    if (m_daemonReady) {
        QNetworkRequest req(QUrl(m_baseUrl + "/accounts/" + target));
        const QByteArray tok = readDaemonAuthToken();
        if (!tok.isEmpty()) {
            req.setRawHeader("X-MessengerX-Token", tok);
        }
        QNetworkReply *reply = m_nam->deleteResource(req);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
    QVariantList next;
    for (int i = 0; i < m_savedAccounts.size(); ++i) {
        const QVariantMap acc = m_savedAccounts.at(i).toMap();
        if (acc.value("id").toString() != target) {
            next.append(acc);
        }
    }
    if (next.size() != m_savedAccounts.size()) {
        m_savedAccounts = next;
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("ui/savedAccounts", m_savedAccounts);
        settings.sync();
        emit savedAccountsChanged();
    }
}

void Backend::setShowUnreadOnly(bool on)
{
    if (m_showUnreadOnly == on) {
        return;
    }
    m_showUnreadOnly = on;
    if (on && m_showArchived) {
        m_showArchived = false;
        emit archivedChanged();
    }
    if (on && m_showRequests) {
        m_showRequests = false;
        emit requestsChanged();
    }
    emit unreadFilterChanged();
    rebuildThreadsModel();
}

void Backend::acceptMessageRequest(const QString &threadId)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty() || !m_loggedIn) {
        return;
    }
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap item = m_allThreads.at(i).toMap();
        if (item.value("id").toString() == tid) {
            item.insert("folder", "inbox");
            item.insert("is_request", false);
            m_allThreads.replace(i, item);
            break;
        }
    }
    if (tid == m_activeThreadId && m_activeThreadIsRequest) {
        m_activeThreadIsRequest = false;
        emit activeThreadChanged();
    }
    rebuildThreadsModel();
    QNetworkReply *reply = postJson("/threads/" + tid + "/accept", QVariantMap());
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    emit toast(trKey("toastRequestAccepted"));
}

void Backend::deleteThread(const QString &threadId)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty() || !m_loggedIn) {
        return;
    }
    for (int i = m_allThreads.size() - 1; i >= 0; --i) {
        if (m_allThreads.at(i).toMap().value("id").toString() == tid) {
            m_allThreads.removeAt(i);
        }
    }
    m_drafts.remove(tid);
    if (m_hub) {
        m_hub->removeThreadItem(tid);
    }
    if (tid == m_activeThreadId) {
        closeThread();
    }
    rebuildThreadsModel();
    QNetworkReply *reply = postJson("/threads/" + tid + "/delete", QVariantMap());
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    emit toast(trKey("toastChatDeleted"));
}

void Backend::markThreadUnread(const QString &threadId)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty()) {
        return;
    }
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap item = m_allThreads.at(i).toMap();
        if (item.value("id").toString() == tid) {
            int cnt = item.value("unread_count").toInt();
            if (cnt <= 0) {
                cnt = 1;
            }
            item.insert("unread_count", cnt);
            item.insert("unread_label", QString::number(cnt));
            m_allThreads.replace(i, item);
            break;
        }
    }
    if (m_hub) {
        m_hub->markThreadUnread(tid);
    }
    if (m_loggedIn && m_daemonReady) {
        QNetworkReply *reply = postJson("/threads/" + tid + "/unread", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
    rebuildThreadsModel();
    emit toast(trKey("toastMarkedUnread"));
}

void Backend::blockUser(const QString &userId, bool block)
{
    const QString uid = userId.trimmed();
    if (uid.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("block", block);
    QNetworkReply *reply = postJson("/users/" + uid + "/block", body);
    reply->setProperty("block_action", block);
    connect(reply, SIGNAL(finished()), this, SLOT(onBlockUserFinished()));
}

void Backend::onBlockUserFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    const bool blocked = reply->property("block_action").toBool();
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid()) {
        if (!err.isEmpty()) {
            emit toast(err);
        }
        return;
    }
    emit toast(trKey(blocked ? "toastUserBlocked" : "toastUserUnblocked"));
}

void Backend::saveDraft(const QString &threadId, const QString &text)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty()) {
        return;
    }
    const QString trimmed = text.trimmed();
    if (trimmed.isEmpty()) {
        if (!m_drafts.contains(tid)) {
            return;
        }
        m_drafts.remove(tid);
    } else {
        if (m_drafts.value(tid) == text) {
            return;
        }
        m_drafts.insert(tid, text);
    }
    m_draftSaveTimer->start();
}

void Backend::flushDrafts()
{
    QVariantMap draftMap;
    for (QHash<QString, QString>::const_iterator it = m_drafts.constBegin(); it != m_drafts.constEnd(); ++it) {
        draftMap.insert(it.key(), it.value());
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/drafts", draftMap);
    settings.sync();
    if (m_activeThreadId.isEmpty()) {
        scheduleThreadsModelRebuild();
    }
}

QString Backend::draftForThread(const QString &threadId) const
{
    return m_drafts.value(threadId.trimmed());
}

void Backend::fetchActiveThreadParticipants()
{
    if (m_activeThreadId.isEmpty() || !m_loggedIn) {
        return;
    }
    QNetworkReply *reply = getRequest("/threads/" + m_activeThreadId + "/participants");
    reply->setProperty("thread_id", m_activeThreadId);
    connect(reply, SIGNAL(finished()), this, SLOT(onParticipantsFinished()));
}

void Backend::refreshActiveThreadInfo()
{
    if (m_activeThreadId.isEmpty() || !m_loggedIn || !m_connected) {
        return;
    }
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/refresh-info", QVariantMap());
    reply->setProperty("refresh_participants", true);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::onParticipantsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    const QString reqTid = reply->property("thread_id").toString();
    reply->deleteLater();
    if (reqTid != m_activeThreadId) {
        return;
    }
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        return;
    }
    QVariantList out;
    const QVariantList rawList = v.toMap().value("participants").toList();
    for (int i = 0; i < rawList.size(); ++i) {
        const QVariantMap p = rawList.at(i).toMap();
        QVariantMap item;
        const QString pid = QString::number(p.value("id").toLongLong());
        const QString pname = p.value("name").toString().trimmed();
        item.insert("id", pid);
        item.insert("name", pname);
        item.insert("nickname", p.value("nickname").toString().trimmed());
        item.insert("avatar_url", resolveAvatarUri(toFileUri(p.value("avatar_path").toString()), m_bbmStyle));
        item.insert("is_admin", p.value("is_admin").toBool());
        item.insert("read_ms", p.value("read_ms").toLongLong());
        item.insert("is_self", pid == m_userId);
        out.append(item);
    }
    if (m_activeThreadParticipants == out) {
        return;
    }
    m_activeThreadParticipants = out;
    ++m_participantsVersion;
    saveActiveThreadToCache();
    if (m_activeThreadIsGroup && !m_rawMessages.isEmpty()) {
        scheduleMessagesModelRebuild();
    }
    emit activeThreadChanged();
}

void Backend::renameActiveThread(const QString &name)
{
    const QString clean = name.trimmed();
    if (m_activeThreadId.isEmpty() || clean.isEmpty() || !m_loggedIn) {
        return;
    }
    m_activeThreadName = clean;
    emit activeThreadChanged();
    QVariantMap body;
    body.insert("name", clean);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/rename", body);
    reply->setProperty("refresh_participants", false);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::setActiveThreadImage(const QString &filePath)
{
    const QString clean = filePath.trimmed();
    if (m_activeThreadId.isEmpty() || clean.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("path", clean);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/image", body);
    reply->setProperty("refresh_participants", false);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::addActiveThreadParticipants(const QStringList &participantIds)
{
    if (m_activeThreadId.isEmpty() || participantIds.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantList ids;
    for (int i = 0; i < participantIds.size(); ++i) {
        const QString pid = participantIds.at(i).trimmed();
        if (!pid.isEmpty()) {
            ids.append(pid);
        }
    }
    if (ids.isEmpty()) {
        return;
    }
    QVariantMap body;
    body.insert("participant_ids", ids);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/participants/add", body);
    reply->setProperty("refresh_participants", true);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::removeActiveThreadParticipant(const QString &contactId)
{
    const QString cid = contactId.trimmed();
    if (m_activeThreadId.isEmpty() || cid.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("contact_id", cid);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/participants/remove", body);
    reply->setProperty("refresh_participants", true);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::leaveActiveGroup()
{
    if (m_activeThreadId.isEmpty() || !m_loggedIn) {
        return;
    }
    const QString tid = m_activeThreadId;
    QVariantMap body;
    body.insert("contact_id", m_userId);
    QNetworkReply *reply = postJson("/threads/" + tid + "/participants/remove", body);
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    for (int i = m_allThreads.size() - 1; i >= 0; --i) {
        if (m_allThreads.at(i).toMap().value("id").toString() == tid) {
            m_allThreads.removeAt(i);
        }
    }
    if (m_hub) {
        m_hub->removeThreadItem(tid);
    }
    closeThread();
    rebuildThreadsModel();
}

void Backend::setActiveThreadAdmin(const QString &contactId, bool isAdmin)
{
    const QString cid = contactId.trimmed();
    if (m_activeThreadId.isEmpty() || cid.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("contact_id", cid);
    body.insert("is_admin", isAdmin);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/admin", body);
    reply->setProperty("refresh_participants", true);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::onThreadActionFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    const bool refreshParts = reply->property("refresh_participants").toBool();
    const QString successToast = reply->property("success_toast").toString();
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid()) {
        if (!err.isEmpty()) {
            emit toast(err);
        }
        return;
    }
    if (!successToast.isEmpty()) {
        emit toast(successToast);
    }
    if (refreshParts && m_activeThreadIsGroup) {
        fetchActiveThreadParticipants();
    }
    refreshThreads();
}

bool Backend::compressImages() const
{
    return m_compressImages;
}

bool Backend::vibrateOnRing() const
{
    return m_vibrateOnRing;
}

void Backend::setVibrateOnRing(bool on)
{
    if (m_vibrateOnRing == on) {
        return;
    }
    m_vibrateOnRing = on;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("call/vibrateOnRing", on);
    settings.sync();
    bb::platform::NotificationDefaultApplicationSettings notifSettings;
    notifSettings.setVibrate(on ? bb::platform::NotificationPolicy::Allow : bb::platform::NotificationPolicy::Deny);
    notifSettings.apply();
    emit vibrateOnRingChanged();
}

void Backend::setCompressImages(bool on)
{
    if (m_compressImages == on) {
        return;
    }
    m_compressImages = on;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/compressImages", m_compressImages);
    settings.sync();
    emit compressImagesChanged();
}

bool Backend::activeStatusVisible() const
{
    return m_activeStatusVisible;
}

void Backend::setActiveStatusVisible(bool on)
{
    if (m_activeStatusVisible != on) {
        m_activeStatusVisible = on;
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("ui/activeStatusVisible", m_activeStatusVisible);
        settings.sync();
        emit activeStatusChanged();
    }
    if (m_daemonReady) {
        QVariantMap body;
        body.insert("visible", m_activeStatusVisible);
        QNetworkReply *reply = postJson("/settings/presence", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

bool Backend::sendReadReceipts() const
{
    return m_sendReadReceipts;
}

void Backend::setSendReadReceipts(bool on)
{
    if (m_sendReadReceipts != on) {
        m_sendReadReceipts = on;
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("ui/sendReadReceipts", m_sendReadReceipts);
        settings.sync();
        emit readReceiptsChanged();
    }
    if (m_daemonReady) {
        QVariantMap body;
        body.insert("enabled", m_sendReadReceipts);
        QNetworkReply *reply = postJson("/settings/read-receipts", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::setThreadNickname(const QString &contactId, const QString &nickname)
{
    const QString cid = contactId.trimmed();
    if (m_activeThreadId.isEmpty() || cid.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("contact_id", cid);
    body.insert("nickname", nickname.trimmed());
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/nickname", body);
    reply->setProperty("refresh_participants", true);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::setThreadQuickEmoji(const QString &emoji)
{
    const QString clean = emoji.trimmed();
    if (m_activeThreadId.isEmpty() || clean.isEmpty() || !m_loggedIn) {
        return;
    }
    m_activeThreadCustomEmoji = clean;
    emit activeThreadChanged();
    QVariantMap body;
    body.insert("emoji", clean);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/emoji", body);
    reply->setProperty("refresh_participants", false);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::setPinnedMessage(const QString &messageId, bool pin)
{
    const QString mid = messageId.trimmed();
    if (m_activeThreadId.isEmpty() || mid.isEmpty() || !m_loggedIn) {
        return;
    }
    if (!pin && m_activeThreadPinnedId == mid) {
        m_activeThreadPinnedId.clear();
        m_activeThreadPinnedText.clear();
        m_activeThreadPinnedSender.clear();
        emit activeThreadChanged();
    }
    QVariantMap body;
    body.insert("message_id", mid);
    body.insert("pin", pin);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/pin", body);
    reply->setProperty("refresh_participants", false);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::bumpMessage(const QString &messageId)
{
    const QString mid = messageId.trimmed();
    if (m_activeThreadId.isEmpty() || mid.isEmpty() || !m_loggedIn || !m_activeThreadEncrypted) {
        return;
    }
    QVariantMap body;
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/messages/" + mid + "/bump", body);
    reply->setProperty("refresh_participants", false);
    reply->setProperty("success_toast", trKey("toastBumped"));
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::setThreadDisappearing(int ttlSeconds)
{
    if (m_activeThreadId.isEmpty() || !m_loggedIn) {
        return;
    }
    m_activeThreadDisappearingTtl = ttlSeconds > 0 ? ttlSeconds : 0;
    emit activeThreadChanged();
    QVariantMap body;
    body.insert("ttl_seconds", m_activeThreadDisappearingTtl);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/disappearing", body);
    reply->setProperty("refresh_participants", false);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

void Backend::setActiveThreadRestricted(bool restricted)
{
    if (m_activeThreadId.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("restricted", restricted);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/restrict", body);
    reply->setProperty("refresh_participants", false);
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadActionFinished()));
}

QString Backend::cacheSizeText() const
{
    return m_cacheSizeText;
}

int Backend::cacheFileCount() const
{
    return m_cacheFileCount;
}

void Backend::refreshCacheStats()
{
    if (!m_daemonReady) {
        return;
    }
    QNetworkReply *reply = getRequest("/cache/stats");
    connect(reply, SIGNAL(finished()), this, SLOT(onCacheStatsFinished()));
}

void Backend::onCacheStatsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        qWarning() << "[CacheStats] failed:" << err;
        return;
    }
    const qint64 bytes = v.toMap().value("total_bytes").toLongLong();
    m_cacheFileCount = v.toMap().value("file_count").toInt();
    m_cacheSizeText = bytes <= 0 ? QString("0 B") : formatFileSize(bytes);
    emit cacheStatsChanged();
}

void Backend::clearMediaCache()
{
    GifAnimator::clearCache();
    if (!m_daemonReady) {
        return;
    }
    QNetworkReply *reply = postJson("/cache/clear", QVariantMap());
    connect(reply, SIGNAL(finished()), this, SLOT(onClearCacheFinished()));
}

void Backend::onClearCacheFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid()) {
        if (!err.isEmpty()) {
            emit toast(err);
        }
        return;
    }
    m_cacheFileCount = 0;
    m_cacheSizeText = QString("0 B");
    clearThreadMsgCache();
    emit cacheStatsChanged();
    emit toast(trKey("toastCacheCleared"));
    probeHealth();
    refreshThreads();
}

void Backend::toggleArchiveThread(const QString &threadId)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty()) {
        return;
    }
    const bool archiving = !m_archivedThreads.contains(tid);
    if (archiving) {
        m_archivedThreads.insert(tid);
    } else {
        m_archivedThreads.remove(tid);
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/archivedThreads", QStringList(m_archivedThreads.toList()));
    settings.sync();
    emit archivedChanged();
    if (!m_activeThreadId.isEmpty() && tid == m_activeThreadId) {
        emit activeThreadChanged();
    }
    rebuildThreadsModel();
    emit toast(trKey(archiving ? "toastArchived" : "toastUnarchived"));
}

void Backend::togglePinThread(const QString &threadId)
{
    const QString tid = threadId.trimmed();
    if (tid.isEmpty()) {
        return;
    }
    const bool pinning = !m_pinnedThreads.contains(tid);
    if (pinning) {
        m_pinnedThreads.insert(tid);
    } else {
        m_pinnedThreads.remove(tid);
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/pinnedThreads", QStringList(m_pinnedThreads.toList()));
    settings.sync();
    if (!m_activeThreadId.isEmpty() && tid == m_activeThreadId) {
        emit activeThreadChanged();
    }
    rebuildThreadsModel();
    emit toast(trKey(pinning ? "toastPinned" : "toastUnpinned"));
}

void Backend::bulkArchiveThreads(const QStringList &threadIds, bool archive)
{
    int changed = 0;
    for (int i = 0; i < threadIds.size(); ++i) {
        const QString tid = threadIds.at(i).trimmed();
        if (tid.isEmpty()) {
            continue;
        }
        if (archive && !m_archivedThreads.contains(tid)) {
            m_archivedThreads.insert(tid);
            ++changed;
        } else if (!archive && m_archivedThreads.contains(tid)) {
            m_archivedThreads.remove(tid);
            ++changed;
        }
    }
    if (changed == 0) {
        return;
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/archivedThreads", QStringList(m_archivedThreads.toList()));
    settings.sync();
    emit archivedChanged();
    rebuildThreadsModel();
    emit toast(trKey(archive ? "toastArchived" : "toastUnarchived"));
}

void Backend::bulkMarkReadThreads(const QStringList &threadIds)
{
    QSet<QString> ids;
    for (int i = 0; i < threadIds.size(); ++i) {
        const QString tid = threadIds.at(i).trimmed();
        if (!tid.isEmpty()) {
            ids.insert(tid);
        }
    }
    if (ids.isEmpty()) {
        return;
    }
    for (QSet<QString>::const_iterator it = ids.begin(); it != ids.end(); ++it) {
        QNetworkReply *reply = postJson("/threads/" + *it + "/read", QVariantMap());
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        clearThreadNotification(*it);
    }
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap item = m_allThreads.at(i).toMap();
        if (ids.contains(item.value("id").toString())) {
            item.insert("unread_count", 0);
            item.insert("unread_label", QString());
            m_allThreads.replace(i, item);
        }
    }
    rebuildThreadsModel();
    emit toast(trKey("toastMarkedRead"));
}

bb::cascades::DataModel *Backend::contactsModel() const
{
    return m_contactsModel;
}

int Backend::contactsCount() const
{
    return m_contactsModel ? m_contactsModel->size() : 0;
}

bool Backend::contactSearching() const
{
    return m_contactSearching;
}

bb::cascades::DataModel *Backend::storiesModel() const
{
    return m_storiesModel;
}

int Backend::storiesCount() const
{
    return m_storiesModel ? m_storiesModel->size() : 0;
}

bool Backend::storiesLoading() const
{
    return m_storiesLoading;
}

QString Backend::storiesError() const
{
    return m_storiesError;
}

QVariantMap Backend::activeStoryBucket() const
{
    return m_activeStoryBucket;
}

QVariantList Backend::activeStoryCards() const
{
    return m_activeStoryCards;
}

bool Backend::storyBucketLoading() const
{
    return m_storyBucketLoading;
}

bool Backend::storyMediaLoading() const
{
    return m_storyMediaLoading;
}

QVariantList Backend::allThreadsList() const
{
    return m_allThreads;
}

void Backend::openMetaAI()
{
    if (!m_loggedIn) {
        return;
    }
    emit openThreadRequested(QString("156025504001094"), trKey("metaAI"), false);
}

QString Backend::trKey(const char *key) const
{
    return m_i18n.value(QLatin1String(key)).toString();
}

QString Backend::language() const
{
    return m_language;
}

QVariantMap Backend::i18n() const
{
    return m_i18n;
}

void Backend::setLanguage(const QString &lang)
{
    const QString norm = normalizeLanguageCode(lang);
    if (m_language == norm) {
        return;
    }
    m_language = norm;
    m_i18n = buildI18nMap(m_language);
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("ui/language", m_language);
    settings.sync();
    if (!m_rawMessages.isEmpty()) {
        rebuildMessagesModel();
    }
    if (!m_allThreads.isEmpty()) {
        rebuildThreadsModel();
    }
    emit languageChanged();
}
int Backend::unreadTotal() const { return m_unreadTotal; }
QString Backend::latestThreadName() const { return m_latestThreadName; }
QString Backend::latestThreadSnippet() const { return m_latestThreadSnippet; }
QString Backend::callDurationText() const
{
    if (m_callState != "connected") {
        return QString();
    }
    int mins = m_callSeconds / 60;
    int secs = m_callSeconds % 60;
    return QString("%1:%2").arg(mins, 2, 10, QChar('0')).arg(secs, 2, 10, QChar('0'));
}
QString Backend::savedXs() const { return m_savedXs; }
QString Backend::savedCUser() const { return m_savedCUser; }
QString Backend::savedDatr() const { return m_savedDatr; }
QString Backend::nativeStepType() const { return m_nativeStepType; }
QString Backend::nativeStepId() const { return m_nativeStepId; }
QString Backend::nativeInstructions() const { return m_nativeInstructions; }
bool Backend::nativeCanCancel() const { return m_nativeCanCancel; }
QString Backend::nativeImageUrl() const { return m_nativeImageUrl; }
QString Backend::nativeWebviewUrl() const { return m_nativeWebviewUrl; }
QVariantList Backend::nativeFields() const { return m_nativeFields; }
QString Backend::nativeSelectFieldId() const { return m_nativeSelectFieldId; }
QVariantList Backend::nativeSelectOptions() const { return m_nativeSelectOptions; }
QString Backend::threadFilter() const { return m_threadFilter; }
DataModel *Backend::threadsModel() const { return m_threadsModel; }
DataModel *Backend::communityThreadsModel() const { return m_communityThreadsModel; }
QString Backend::activeCommunityId() const { return m_activeCommunityId; }
QString Backend::activeCommunityName() const { return m_activeCommunityName; }
DataModel *Backend::messagesModel() const { return m_messagesModel; }

void Backend::setBusy(bool b)
{
    if (m_busy != b) {
        m_busy = b;
        emit busyChanged();
    }
}

QNetworkReply *Backend::getRequest(const QString &path)
{
    QNetworkRequest req(QUrl(m_baseUrl + path));
    const QByteArray tok = readDaemonAuthToken();
    if (!tok.isEmpty()) {
        req.setRawHeader("X-MessengerX-Token", tok);
    }
    return m_nam->get(req);
}

QNetworkReply *Backend::postJson(const QString &path, const QVariantMap &payload)
{
    QByteArray body;
    JsonDataAccess jda;
    jda.saveToBuffer(QVariant(payload), &body);
    QNetworkRequest req(QUrl(m_baseUrl + path));
    req.setHeader(QNetworkRequest::ContentTypeHeader, "application/json");
    const QByteArray tok = readDaemonAuthToken();
    if (!tok.isEmpty()) {
        req.setRawHeader("X-MessengerX-Token", tok);
    }
    return m_nam->post(req, body);
}

QVariant Backend::parseJsonReply(QNetworkReply *reply, QString *errorOut) const
{
    QByteArray data = reply->readAll();
    int statusCode = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();

    JsonDataAccess jda;
    QVariant parsed = jda.loadFromBuffer(data);

    if (statusCode == 401) {
        invalidateDaemonAuthToken();
    }
    if (reply->error() != QNetworkReply::NoError || statusCode >= 400) {
        QString msg;
        if (parsed.type() == QVariant::Map) {
            msg = parsed.toMap().value("error").toString();
        }
        if (msg.isEmpty()) {
            msg = reply->errorString();
        }
        if (errorOut) {
            *errorOut = msg;
        }
        return QVariant();
    }
    if (jda.hasError()) {
        if (errorOut) {
            *errorOut = jda.error().errorMessage();
        }
        return QVariant();
    }
    return parsed;
}

void Backend::probeHealth()
{
    if (m_shuttingDown || m_healthInFlight) {
        return;
    }
    m_healthInFlight = true;
    QNetworkReply *reply = getRequest("/health");
    connect(reply, SIGNAL(finished()), this, SLOT(onHealthFinished()));
}

void Backend::onHealthFinished()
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
        if (!m_daemonReady) {
            ++m_healthMissCount;
            if ((m_healthMissCount == 3 || m_healthMissCount == 10 || m_healthMissCount == 18 || m_healthMissCount == 35)
                && m_appFullscreen
                && (!m_daemon || m_daemon->state() == QProcess::NotRunning)) {
                invokeHeadlessStart();
            }
            if (m_healthMissCount >= 65
                && !isHeadlessRunning()
                && m_daemon && m_daemon->state() == QProcess::NotRunning) {
                qWarning() << "Headless daemon did not respond; starting local fallback daemon";
                startDaemon();
            }
        }
        return;
    }

    m_healthMissCount = 0;
    bool wasReady = m_daemonReady;
    bool wasLoggedIn = m_loggedIn;
    m_daemonReady = true;
    m_healthTimer->stop();
    GifAnimator::configure(m_baseUrl, readDaemonAuthToken());

    applyStatusMap(v.toMap());
    if (m_pendingCallAccept) {
        m_pendingCallAccept = false;
        acceptCall();
    }
    if (!wasReady && !m_polling) {
        pollEvents();
        fetchSavedAccounts();
    }
    if (!wasReady && !m_autoUpdateChecked) {
        m_autoUpdateChecked = true;
        QSettings settings("Nhatu3rn", "Messenger10");
        qint64 lastCheck = settings.value("update/lastCheckEpoch", 0).toLongLong();
        qint64 nowSec = QDateTime::currentMSecsSinceEpoch() / 1000;
        if (nowSec - lastCheck >= 86400) {
            checkForUpdates(false);
        }
    }
    if (m_loggedIn && !wasLoggedIn) {
        refreshThreads();
    }
}

void Backend::applyStatusMap(const QVariantMap &m)
{
    bool wasLoggedIn = m_loggedIn;
    bool wasConnected = m_connected;
    m_loggedIn = m.value("logged_in").toBool();
    m_connected = m.value("connected").toBool();
    m_e2eeConnected = m.value("e2ee_connected").toBool();
    m_e2eeStatus = m.value("e2ee_status").toString();
    m_historyEnrolled = m.value("history_enrolled").toBool();
    m_historyStatus = m.value("history_status").toString();
    m_userName = m.value("name").toString();
    m_userId = m.value("user_id").toString();
    m_userUsername = m.value("username").toString();
    m_userEmail = m.value("email").toString();
    m_userAvatarUrl = toFileUri(m.value("avatar_path").toString());
    {
        QStringList parts = m_userName.trimmed().split(' ', QString::SkipEmptyParts);
        if (parts.size() >= 2) {
            m_userInitials = (parts.first().left(1) + parts.last().left(1)).toUpper();
        } else if (parts.size() == 1) {
            m_userInitials = parts.first().left(1).toUpper();
        } else {
            m_userInitials = "?";
        }
    }
    QString lastErr = m.value("last_error").toString();
    if (!lastErr.isEmpty()) {
        m_lastError = lastErr;
        if (!m_loggedIn && (lastErr.contains("no longer valid", Qt::CaseInsensitive)
            || lastErr.contains("checkpoint", Qt::CaseInsensitive)
            || lastErr.contains("challenge", Qt::CaseInsensitive))) {
            m_savedXs.clear();
            m_savedRaw.clear();
            QSettings settings("Nhatu3rn", "Messenger10");
            settings.remove("cookies/xs");
            settings.remove("cookies/raw");
            settings.sync();
        }
    } else if (m_loggedIn && m_connected) {
        m_lastError.clear();
    }

    if (m_loggedIn && m_connected && !m_outboxQueue.isEmpty() && !m_outboxFlushing) {
        QTimer::singleShot(400, this, SLOT(flushOutboxQueue()));
    }
    if (m.contains("active_call") && m.value("active_call").type() == QVariant::Map && m_callState.isEmpty()) {
        const QVariantMap c = m.value("active_call").toMap();
        const QString st = c.value("state").toString();
        if (st == "ringing" || st == "calling" || st == "ringing_out" || st == "connected") {
            m_callState = st;
            m_callCallerName = c.value("caller_name").toString().trimmed();
            if (m_callCallerName.isEmpty()) {
                m_callCallerName = c.value("caller_id").toString().trimmed();
            }
            m_callType = c.value("call_type").toString().trimmed();
            if (m_callType.isEmpty()) {
                m_callType = "voice";
            }
            m_callCallerAvatarUrl = findThreadById(c.value("caller_id").toString()).value("avatar_url").toString();
            m_callMinimized = false;
            emit callChanged();
            if (st == "ringing" && m_appFullscreen) {
                m_callAudio->startTone(true);
            } else if (st == "calling" || st == "ringing_out") {
                m_callAudio->startTone(false);
            } else if (st == "connected") {
                const qint64 connTs = c.value("connected_at").toLongLong();
                m_callSeconds = (connTs > 0)
                    ? qMax(0, static_cast<int>((QDateTime::currentMSecsSinceEpoch() / 1000) - connTs))
                    : 0;
                m_callDurationTimer->start();
                updateCallProximity();
                updateCallScreenIdleMode();
                if (!m_callAudio->isCallAudioRunning()) {
                    m_callAudio->startPlayback("127.0.0.1", 18080);
                }
                if (m_callType == "video" && !m_callVideo->isRunning()) {
                    m_callVideo->startVideo("127.0.0.1", 18080);
                }
                if (m_pendingCallVideo) {
                    m_pendingCallVideo = false;
                    setCallMinimized(false);
                    if (m_callType != "video") {
                        upgradeToVideoCall();
                    } else if (!m_callCameraEnabled) {
                        toggleCamera();
                    }
                }
            }
        }
    }

    if (!m_daemonReady) {
        m_statusText = "Starting local Messenger engine...";
    } else if (!m_loggedIn) {
        m_statusText = lastErr.isEmpty() ? "Sign in with Facebook cookies" : ("Error: " + lastErr);
    } else if (m_connected) {
        QString who = m_userName.isEmpty() ? "Connected" : ("Connected as " + m_userName);
        QString e2 = m_e2eeStatus.isEmpty() ? (m_e2eeConnected ? "connected" : "connecting...") : m_e2eeStatus;
        if (m_e2eeConnected && m_historyEnrolled) {
            m_statusText = who + " (E2EE + History)";
        } else {
            m_statusText = who + " (E2EE: " + e2 + ")";
        }
    } else {
        m_statusText = lastErr.isEmpty() ? trKey("connectingCallEllipsis") : trKey("reconnecting");
    }
    emit stateChanged();

    if (m_loggedIn && !wasLoggedIn) {
        upsertSavedAccount();
        fetchSavedAccounts();
        refreshThreads();
    } else if (m_loggedIn && !m_userId.isEmpty() && m_savedAccounts.isEmpty()) {
        upsertSavedAccount();
    }
    if (m_connected && !wasConnected && !m_activeStatusVisible) {
        QVariantMap body;
        body.insert("visible", false);
        QNetworkReply *presReply = postJson("/settings/presence", body);
        connect(presReply, SIGNAL(finished()), presReply, SLOT(deleteLater()));
    }
    if (m_connected && !wasConnected && !m_sendReadReceipts) {
        QVariantMap body;
        body.insert("enabled", false);
        QNetworkReply *rrReply = postJson("/settings/read-receipts", body);
        connect(rrReply, SIGNAL(finished()), rrReply, SLOT(deleteLater()));
    }
}

void Backend::login(const QString &xs, const QString &cUser, const QString &datr)
{
    loginBundle(xs, cUser, datr, QString());
}

void Backend::loginBundle(const QString &xs, const QString &cUser, const QString &datr, const QString &rawCookies)
{
    if (!m_daemonReady) {
        m_lastError = trKey("toastStarting");
        emit stateChanged();
        emit toast(m_lastError);
        return;
    }
    QString cleanXs = xs.trimmed();
    QString cleanCUser = cUser.trimmed();
    QString cleanDatr = datr.trimmed();
    QString cleanRaw = rawCookies.trimmed();

    QVariantMap extracted;
    if (!cleanRaw.isEmpty()) {
        extracted = extractCookieFields(cleanRaw);
        if (cleanXs.isEmpty()) {
            cleanXs = extracted.value("xs").toString();
        }
        if (cleanCUser.isEmpty()) {
            cleanCUser = extracted.value("c_user").toString();
        }
        if (cleanDatr.isEmpty()) {
            cleanDatr = extracted.value("datr").toString();
        }
    }

    bool rawHasAll = !extracted.value("xs").toString().isEmpty()
        && !extracted.value("c_user").toString().isEmpty()
        && !extracted.value("datr").toString().isEmpty();

    if (cleanXs.isEmpty() || cleanCUser.isEmpty() || cleanDatr.isEmpty()) {
        m_lastError = trKey("toastCookieRequired");
        emit stateChanged();
        emit toast(m_lastError);
        return;
    }
    m_lastError.clear();
    emit stateChanged();
    setBusy(true);
    m_pendingXs = cleanXs;
    m_pendingCUser = cleanCUser;
    m_pendingDatr = cleanDatr;
    m_pendingRaw = rawHasAll ? cleanRaw : QString();
    QVariantMap body;
    if (rawHasAll) {
        body.insert("raw", cleanRaw);
    } else {
        body.insert("xs", m_pendingXs);
        body.insert("c_user", m_pendingCUser);
        body.insert("datr", m_pendingDatr);
    }
    QNetworkReply *reply = postJson("/login", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onLoginFinished()));
}

void Backend::clearNativeLoginState()
{
    m_nativeStepType.clear();
    m_nativeStepId.clear();
    m_nativeInstructions.clear();
    m_nativeCanCancel = false;
    m_nativeImageUrl.clear();
    m_nativeWebviewUrl.clear();
    m_nativeFields.clear();
    m_nativeSelectFieldId.clear();
    m_nativeSelectOptions.clear();
}

void Backend::resetNativeLogin()
{
    bool wasWaitingOrPending = (m_nativeReply != 0) || (m_nativeStepType == "display_and_wait");
    if (m_nativeReply) {
        m_nativeReply->abort();
        m_nativeReply = 0;
    }
    if (m_nativeCancelReply) {
        m_nativeCancelReply->abort();
        m_nativeCancelReply = 0;
    }
    setBusy(false);
    if (wasWaitingOrPending && m_daemonReady) {
        m_nativeCancelReply = postJson("/login/native/cancel", QVariantMap());
        connect(m_nativeCancelReply, SIGNAL(finished()), this, SLOT(onNativeCancelFinished()));
    }
    clearNativeLoginState();
    emit nativeLoginChanged();
}

void Backend::onNativeCancelFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    if (reply == m_nativeCancelReply) {
        m_nativeCancelReply = 0;
    }
    reply->deleteLater();
}

void Backend::startNativeLogin(const QString &platform)
{
    if (!m_daemonReady) {
        m_lastError = trKey("toastStarting");
        emit stateChanged();
        return;
    }
    if (m_nativeCancelReply) {
        m_nativeCancelReply->abort();
        m_nativeCancelReply = 0;
    }
    if (m_nativeReply) {
        m_nativeReply->abort();
        m_nativeReply = 0;
    }
    m_lastError.clear();
    clearNativeLoginState();
    emit stateChanged();
    emit nativeLoginChanged();
    setBusy(true);

    QVariantMap body;
    if (!platform.trimmed().isEmpty()) {
        body.insert("platform", platform.trimmed());
    }
    m_nativeReply = postJson("/login/native/start", body);
    connect(m_nativeReply, SIGNAL(finished()), this, SLOT(onNativeLoginFinished()));
}

void Backend::submitNativeLogin(const QVariantMap &inputs, const QString &cookiesRaw)
{
    if (!m_daemonReady) {
        m_lastError = trKey("toastStarting");
        emit stateChanged();
        return;
    }
    if (m_nativeReply) {
        return;
    }
    m_lastError.clear();
    emit stateChanged();
    if (m_nativeStepType != "display_and_wait" || !cookiesRaw.trimmed().isEmpty() || !inputs.isEmpty()) {
        setBusy(true);
    }
    QVariantMap body;
    if (!inputs.isEmpty()) {
        body.insert("inputs", inputs);
    }
    if (!cookiesRaw.trimmed().isEmpty()) {
        body.insert("cookies_raw", cookiesRaw.trimmed());
    }
    m_nativeReply = postJson("/login/native/step", body);
    connect(m_nativeReply, SIGNAL(finished()), this, SLOT(onNativeLoginFinished()));
}

void Backend::cancelNativeLogin()
{
    if (!m_daemonReady) {
        return;
    }
    if (m_nativeReply) {
        m_nativeReply->abort();
        m_nativeReply = 0;
    }
    setBusy(true);
    m_nativeReply = postJson("/login/native/cancel", QVariantMap());
    connect(m_nativeReply, SIGNAL(finished()), this, SLOT(onNativeLoginFinished()));
}

void Backend::onNativeLoginFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    bool isStale = (m_nativeReply != 0 && reply != m_nativeReply);
    if (reply == m_nativeReply) {
        m_nativeReply = 0;
    }
    reply->deleteLater();
    if (isStale || reply->error() == QNetworkReply::OperationCanceledError) {
        return;
    }
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[login/native] failed:" << err;
        }
        if (err.contains("native login session is not active", Qt::CaseInsensitive)) {
            clearNativeLoginState();
            emit nativeLoginChanged();
            m_lastError = trKey("toastNativeSessionExpired");
        } else {
            m_lastError = err.isEmpty() ? trKey("toastLoginFailed") : err;
        }
        emit stateChanged();
        emit toast(m_lastError);
        return;
    }

    QVariantMap m = v.toMap();
    if (m.value("completed").toBool()) {
        clearNativeLoginState();
        m_savedXs.clear();
        m_savedRaw.clear();
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.remove("cookies/xs");
        settings.remove("cookies/raw");
        settings.sync();
        m_lastError.clear();
        applyStatusMap(m.value("status").toMap());
        emit nativeLoginChanged();
        emit loginSucceeded();
        refreshThreads();
        return;
    }

    m_nativeStepType = m.value("type").toString();
    m_nativeStepId = m.value("step_id").toString();
    m_nativeInstructions = m.value("instructions").toString();
    m_nativeCanCancel = m.value("can_cancel").toBool();
    m_nativeImageUrl = toFileUri(m.value("image_path").toString());
    m_nativeWebviewUrl = m.value("webview_url").toString();
    m_nativeFields.clear();
    m_nativeSelectFieldId.clear();
    m_nativeSelectOptions.clear();

    QVariantList rawFields = m.value("fields").toList();
    for (int i = 0; i < rawFields.size(); ++i) {
        QVariantMap f = rawFields.at(i).toMap();
        if (f.value("type").toString() == "select" && m_nativeSelectFieldId.isEmpty()) {
            m_nativeSelectFieldId = f.value("id").toString();
            QVariantList opts = f.value("options").toList();
            QVariantList labels = f.value("option_labels").toList();
            for (int j = 0; j < opts.size(); ++j) {
                QVariantMap item;
                item.insert("value", opts.at(j).toString());
                item.insert("label", j < labels.size() ? labels.at(j).toString() : opts.at(j).toString());
                m_nativeSelectOptions.append(item);
            }
        } else {
            m_nativeFields.append(f);
        }
    }

    emit nativeLoginChanged();

    if (m_nativeStepType == "display_and_wait") {
        submitNativeLogin(QVariantMap(), QString());
    }
}

QVariantMap Backend::extractCookieFields(const QString &raw) const
{
    QVariantMap out;
    QString s = raw.trimmed();
    if (s.isEmpty()) {
        return out;
    }

    JsonDataAccess jda;
    QVariant parsed = jda.loadFromBuffer(s.toUtf8());
    if (!jda.hasError()) {
        if (parsed.type() == QVariant::List) {
            QVariantList arr = parsed.toList();
            for (int i = 0; i < arr.size(); ++i) {
                QVariantMap item = arr.at(i).toMap();
                QString name = item.value("name").toString().trimmed();
                QString val = item.value("value").toString().trimmed();
                if ((name == "xs" || name == "c_user" || name == "datr") && !val.isEmpty()) {
                    out.insert(name, val);
                }
            }
            if (!out.isEmpty()) {
                return out;
            }
        } else if (parsed.type() == QVariant::Map) {
            QVariantMap obj = parsed.toMap();
            QStringList keys;
            keys << "xs" << "c_user" << "datr";
            for (int i = 0; i < keys.size(); ++i) {
                QString k = keys.at(i);
                QString val = obj.value(k).toString().trimmed();
                if (!val.isEmpty()) {
                    out.insert(k, val);
                }
            }
            if (!out.isEmpty()) {
                return out;
            }
        }
    }

    if (s.startsWith("cookie:", Qt::CaseInsensitive)) {
        s = s.mid(7).trimmed();
    }
    if (s.contains('\n') && !s.contains(';')) {
        QStringList lines = s.split('\n', QString::SkipEmptyParts);
        for (int i = 0; i < lines.size(); ++i) {
            QString line = lines.at(i).trimmed();
            if (line.isEmpty() || line.startsWith('#')) {
                continue;
            }
            QStringList cols = line.split('\t');
            QString name, val;
            if (cols.size() >= 7) {
                name = cols.at(5).trimmed();
                val = cols.at(6).trimmed();
            } else if (cols.size() == 2) {
                name = cols.at(0).trimmed();
                val = cols.at(1).trimmed();
            } else {
                int eq = line.indexOf('=');
                if (eq > 0) {
                    name = line.left(eq).trimmed();
                    val = line.mid(eq + 1).trimmed();
                }
            }
            if ((name == "xs" || name == "c_user" || name == "datr") && !val.isEmpty()) {
                out.insert(name, val);
            }
        }
        return out;
    }

    QStringList parts = s.split(';', QString::SkipEmptyParts);
    for (int i = 0; i < parts.size(); ++i) {
        QString part = parts.at(i).trimmed();
        int eq = part.indexOf('=');
        if (eq > 0) {
            QString name = part.left(eq).trimmed();
            QString val = part.mid(eq + 1).trimmed();
            if ((name == "xs" || name == "c_user" || name == "datr") && !val.isEmpty()) {
                out.insert(name, val);
            }
        }
    }
    return out;
}

void Backend::onLoginFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[login] failed:" << err;
        }
        m_lastError = trKey("toastLoginFailed");
        emit stateChanged();
        emit toast(m_lastError);
        return;
    }
    if (!m_pendingXs.isEmpty() && !m_pendingCUser.isEmpty() && !m_pendingDatr.isEmpty()) {
        m_savedXs = m_pendingXs;
        m_savedCUser = m_pendingCUser;
        m_savedDatr = m_pendingDatr;
        m_savedRaw = m_pendingRaw;
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("cookies/xs", m_savedXs);
        settings.setValue("cookies/c_user", m_savedCUser);
        settings.setValue("cookies/datr", m_savedDatr);
        if (!m_savedRaw.isEmpty()) {
            settings.setValue("cookies/raw", m_savedRaw);
        } else {
            settings.remove("cookies/raw");
        }
        settings.sync();
    }
    m_lastError.clear();
    applyStatusMap(v.toMap());
    emit loginSucceeded();
    refreshThreads();
}

void Backend::logout()
{
    setBusy(true);
    QNetworkReply *reply = postJson("/logout", QVariantMap());
    connect(reply, SIGNAL(finished()), this, SLOT(onLogoutFinished()));
}

void Backend::onLogoutFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    setBusy(false);

    QString err;
    parseJsonReply(reply, &err);
    GifAnimator::clearCache();
    m_loggedIn = false;
    m_connected = false;
    m_e2eeConnected = false;
    m_historyEnrolled = false;
    m_historyStatus.clear();
    m_pinError.clear();
    if (m_pinBusy) {
        m_pinBusy = false;
    }
    m_threadsRefreshing = false;
    m_outboxQueue.clear();
    m_outboxFlushing = false;
    {
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.remove("outbox/queue");
        settings.sync();
    }
    m_threadsRefreshPending = false;
    m_threadsRefreshTimer->stop();
    m_threadsRebuildTimer->stop();
    m_messagesRebuildTimer->stop();
    clearThreadMsgCache();
    m_storiesModel->clear();
    m_storiesError.clear();
    m_activeStoryBucket.clear();
    m_activeStoryCards.clear();
    emit storiesChanged();
    emit activeStoryChanged();
    stopLiveLocation();
    m_userName.clear();
    m_userId.clear();
    m_userUsername.clear();
    m_userEmail.clear();
    m_userAvatarUrl.clear();
    m_userInitials.clear();
    m_lastError.clear();
    m_savedXs.clear();
    m_savedCUser.clear();
    m_savedDatr.clear();
    m_savedRaw.clear();
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.remove("cookies");
    settings.sync();
    if (m_hub) {
        m_hub->clearAllItems();
    }
    ++m_chatRequestSerial;
    m_activeThreadId.clear();
    m_activeThreadName.clear();
    m_activeThreadAvatarUrl.clear();
    m_activeThreadInitials.clear();
    m_activeThreadAvatarBg.clear();
    m_activeThreadOnline = false;
    m_activeThreadLastActiveMs = 0;
    m_activeThreadTypingText.clear();
    m_peerTypingTimer->stop();
    m_activeThreadEncrypted = false;
    m_activeThreadCanCall = false;
    m_activeThreadIsGroup = false;
    m_activeThreadIsRequest = false;
    m_activeThreadParticipants.clear();
    m_activeThreadPinnedId.clear();
    m_activeThreadPinnedText.clear();
    m_activeThreadPinnedSender.clear();
    m_activeThreadCustomEmoji.clear();
    m_activeThreadThemeFbid = 0;
    m_activeThreadDisappearingTtl = 0;
    m_activeThreadInviteLink.clear();
    m_activeThreadDescription.clear();
    m_activeThreadMemberCount = 0;
    m_activeThreadIsCommunity = false;
    m_highlightedMessageId.clear();
    m_highlightTimer->stop();
    m_activeThreadReadWatermarkMs = 0;
    m_activeThreadDeliveredWatermarkMs = 0;
    m_pendingMedia.clear();
    m_downloads.clear();
    emit downloadsChanged();
    m_showRequests = false;
    m_showUnreadOnly = false;
    m_onlineThreads.clear();
    m_requestsCount = 0;
    m_drafts.clear();
    settings.remove("ui/drafts");
    settings.sync();
    m_allThreads.clear();
    m_threadFilter.clear();
    m_threadsModel->clear();
    m_activeCommunityId.clear();
    m_activeCommunityName.clear();
    m_communityThreadsModel->clear();
    emit activeCommunityChanged();
    m_unreadTotal = 0;
    m_latestThreadName.clear();
    m_latestThreadSnippet.clear();
    m_rawMessages.clear();
    m_messagesModel->clear();
    m_messageIds.clear();
    m_statusText = "Signed out";
    emit stateChanged();
    emit threadFilterChanged();
    emit threadsSummaryChanged();
    emit activeThreadChanged();
}

void Backend::refreshThreads()
{
    if (!m_loggedIn) {
        return;
    }
    if (m_threadsRefreshing) {
        m_threadsRefreshPending = true;
        return;
    }
    if (!m_threadsRefreshTimer->isActive()) {
        m_threadsRefreshTimer->start();
    }
}

void Backend::doRefreshThreads()
{
    if (!m_loggedIn || m_threadsRefreshing) {
        return;
    }
    m_threadsRefreshing = true;
    QNetworkReply *reply = getRequest("/threads");
    connect(reply, SIGNAL(finished()), this, SLOT(onThreadsFinished()));
}

void Backend::onThreadsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    m_threadsRefreshing = false;

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[threads] failed:" << err;
            emit toast(trKey("toastThreadsFailed"));
        }
        if (m_threadsRefreshPending) {
            m_threadsRefreshPending = false;
            refreshThreads();
        }
        if (m_bbmSwitching) {
            completeBbmStyleSwitch();
        }
        return;
    }
    QVariantList list = v.toMap().value("threads").toList();
    if (m_bbmSwitching) {
        m_bbmSwitchTimeoutTimer->stop();
        const bool target = m_bbmTargetStyle;
        const bool changed = (m_bbmStyle != target);
        if (changed) {
            m_bbmStyle = target;
            QSettings settings("Nhatu3rn", "Messenger10");
            settings.setValue("ui/bbmStyle", m_bbmStyle);
            settings.sync();
            applyTheme();
        }
        setThreadsList(list);
        if (changed && !m_rawMessages.isEmpty()) {
            rebuildMessagesModel();
        }
        m_bbmSwitching = false;
        emit stateChanged();
        emit activeThreadChanged();
        if (changed) {
            emit bbmStyleChanged();
        }
        emit bbmSwitchingChanged();
    } else {
        setThreadsList(list);
    }
    if (m_threadsRefreshPending) {
        m_threadsRefreshPending = false;
        refreshThreads();
    }
}

void Backend::scheduleThreadsModelRebuild()
{
    if (!m_threadsRebuildTimer->isActive()) {
        m_threadsRebuildTimer->start();
    }
}

void Backend::flushThreadsModelRebuild()
{
    rebuildThreadsModel();
}

void Backend::scheduleMessagesModelRebuild()
{
    if (!m_messagesRebuildTimer->isActive()) {
        m_messagesRebuildTimer->start();
    }
}

void Backend::flushMessagesModelRebuild()
{
    rebuildMessagesModel();
}

void Backend::saveActiveThreadToCache()
{
    if (m_activeThreadId.isEmpty() || m_rawMessages.isEmpty()) {
        return;
    }
    static const int kMaxCachedThreads = 8;
    CachedThreadMessages entry;
    entry.rawMessages = m_rawMessages;
    entry.builtRows = m_lastBuiltRows;
    entry.messageIds = m_messageIds;
    entry.participants = m_activeThreadParticipants;
    entry.hasMoreHistory = m_hasMoreHistory;
    m_threadMsgCache.insert(m_activeThreadId, entry);
    m_threadMsgCacheOrder.removeAll(m_activeThreadId);
    m_threadMsgCacheOrder.append(m_activeThreadId);
    while (m_threadMsgCacheOrder.size() > kMaxCachedThreads) {
        const QString oldest = m_threadMsgCacheOrder.takeFirst();
        m_threadMsgCache.remove(oldest);
    }
}

void Backend::invalidateThreadCache(const QString &threadId)
{
    if (threadId.isEmpty()) {
        return;
    }
    m_threadMsgCache.remove(threadId);
    m_threadMsgCacheOrder.removeAll(threadId);
}

void Backend::clearThreadMsgCache()
{
    m_threadMsgCache.clear();
    m_threadMsgCacheOrder.clear();
}

void Backend::loadMoreThreads()
{
    if (!m_loggedIn) {
        return;
    }
    setBusy(true);
    QNetworkReply *reply = postJson("/threads/more", QVariantMap());
    connect(reply, SIGNAL(finished()), this, SLOT(onMoreThreadsFinished()));
}

void Backend::onMoreThreadsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[threads/more] failed:" << err;
            emit toast(trKey("toastThreadsFailed"));
        }
        return;
    }
    QVariantList list = v.toMap().value("threads").toList();
    setThreadsList(list);
}

void Backend::setThreadFilter(const QString &filter)
{
    QString clean = filter.trimmed();
    if (clean == m_threadFilter) {
        return;
    }
    m_threadFilter = clean;
    if (clean.length() < 2) {
        m_globalSearchTimer->stop();
        m_lastGlobalSearchQuery.clear();
        m_searchHitSnippets.clear();
    } else {
        m_globalSearchTimer->start();
    }
    emit threadFilterChanged();
    rebuildThreadsModel();
}

void Backend::runGlobalSearch()
{
    if (m_shuttingDown || !m_daemonReady || !m_loggedIn) {
        return;
    }
    const QString q = m_threadFilter.trimmed();
    if (q.length() < 2) {
        return;
    }
    m_lastGlobalSearchQuery = q;
    QNetworkReply *reply = getRequest("/search?q=" + QString::fromUtf8(QUrl::toPercentEncoding(q)));
    connect(reply, SIGNAL(finished()), this, SLOT(onGlobalSearchFinished()));
}

void Backend::onGlobalSearchFinished()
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
    if (m_threadFilter.trimmed() != m_lastGlobalSearchQuery) {
        return;
    }
    m_searchHitSnippets.clear();
    const QVariantList results = v.toMap().value("results").toList();
    for (int i = 0; i < results.size(); ++i) {
        const QVariantMap r = results.at(i).toMap();
        const QString tid = QString::number(r.value("thread_id").toLongLong());
        const QString txt = r.value("text").toString().trimmed();
        if (!tid.isEmpty() && !txt.isEmpty() && !m_searchHitSnippets.contains(tid)) {
            m_searchHitSnippets.insert(tid, txt);
        }
    }
    rebuildThreadsModel();
}

void Backend::setThreadsList(const QVariantList &rawList)
{
    m_allThreads.clear();
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    bool muteChanged = false;
    for (int i = 0; i < rawList.size(); ++i) {
        const QVariantMap norm = normalizeThread(rawList.at(i).toMap());
        const QString tid = norm.value("id").toString();
        const qint64 muteExp = norm.value("mute_expire_ms").toLongLong();
        if ((muteExp == -1 || muteExp > nowMs) && !m_mutedThreads.contains(tid)) {
            m_mutedThreads.insert(tid);
            muteChanged = true;
        }
        m_allThreads.append(norm);
        if (m_hub) {
            m_hub->updateThreadTitle(tid, norm.value("name").toString());
            if (!norm.value("encrypted").toBool() && norm.value("unread_count").toInt() == 0) {
                m_hub->syncThreadRead(tid, norm.value("last_activity_ms").toLongLong());
            }
        }
    }
    if (muteChanged) {
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("ui/mutedThreads", QStringList(m_mutedThreads.toList()));
        settings.sync();
    }
    scheduleThreadsModelRebuild();
    tryOpenPendingThread();
}

static bool threadLastActivityDesc(const QVariant &a, const QVariant &b)
{
    const qint64 ta = a.toMap().value("last_activity_ms").toLongLong();
    const qint64 tb = b.toMap().value("last_activity_ms").toLongLong();
    if (ta != tb) {
        return ta > tb;
    }
    return a.toMap().value("id").toString() < b.toMap().value("id").toString();
}

void Backend::openCommunity(const QString &communityId, const QString &communityName)
{
    m_activeCommunityId = communityId;
    m_activeCommunityName = communityName;
    rebuildCommunityThreadsModel();
    emit activeCommunityChanged();
}

void Backend::closeCommunity()
{
    if (m_activeCommunityId.isEmpty() && m_activeCommunityName.isEmpty()) {
        return;
    }
    m_activeCommunityId.clear();
    m_activeCommunityName.clear();
    m_communityThreadsModel->clear();
    emit activeCommunityChanged();
}

void Backend::setCommunityCustomName(const QString &communityId, const QString &name)
{
    const QString cid = communityId.trimmed();
    if (cid.isEmpty()) {
        return;
    }
    const QString trimmed = name.trimmed();
    if (trimmed.isEmpty()) {
        m_communityNames.remove(cid);
    } else {
        m_communityNames.insert(cid, trimmed);
    }
    QSettings settings("Nhatu3rn", "Messenger10");
    QVariantMap out;
    for (QMap<QString, QString>::const_iterator it = m_communityNames.constBegin(); it != m_communityNames.constEnd(); ++it) {
        out.insert(it.key(), it.value());
    }
    settings.setValue("ui/communityNames", out);
    settings.sync();
    if (m_activeCommunityId == cid) {
        m_activeCommunityName = trimmed.isEmpty() ? trKey("communityBadge") : trimmed;
        emit activeCommunityChanged();
    }
    rebuildThreadsModel();
}

void Backend::rebuildCommunityThreadsModel()
{
    m_communityThreadsModel->clear();
    if (m_activeCommunityId.isEmpty()) {
        return;
    }
    QVariantList items;
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap item = m_allThreads.at(i).toMap();
        if (item.value("is_community_folder_raw").toBool()) {
            continue;
        }
        if (item.value("parent_thread_key").toString() != m_activeCommunityId) {
            continue;
        }
        const QString tid = item.value("id").toString();
        const bool isArchived = m_archivedThreads.contains(tid);
        const bool isRequest = item.value("is_request").toBool();
        if (isArchived || isRequest) {
            continue;
        }
        const bool isPinned = m_pinnedThreads.contains(tid);
        const QString draft = m_drafts.value(tid).trimmed();
        const bool hasDraft = !draft.isEmpty();
        item.insert("archived", false);
        item.insert("pinned", isPinned);
        item.insert("has_draft", hasDraft);
        item.insert("draft_text", draft);
        if (hasDraft) {
            item.insert("snippet", trKey("draftPrefix") + draft);
        }
        items.append(item);
    }
    qSort(items.begin(), items.end(), threadLastActivityDesc);
    m_communityThreadsModel->append(items);
}

void Backend::rebuildThreadsModel()
{
    QString q = m_threadFilter.toLower();
    QHash<QString, QVariantMap> folderMeta;
    for (int i = 0; i < m_allThreads.size(); ++i) {
        const QVariantMap item = m_allThreads.at(i).toMap();
        if (item.value("is_community_folder_raw").toBool()) {
            folderMeta.insert(item.value("id").toString(), item);
        }
    }

    QVariantList pinned;
    QVariantList normal;
    QHash<QString, QVariantList> communityGroups;
    int totalUnread = 0;
    int reqCount = 0;
    QString topName;
    QString topSnippet;
    QVariantList nextOnline;
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap item = m_allThreads.at(i).toMap();
        if (item.value("is_community_folder_raw").toBool()) {
            continue;
        }
        const QString rawName = item.value("raw_name").toString();
        if (!rawName.isEmpty()) {
            const QString peerNick = item.value("peer_nickname").toString().trimmed();
            const QString dispName = (m_showNicknames && !peerNick.isEmpty()) ? peerNick : rawName;
            item.insert("name", dispName);
            item.insert("initials", threadInitials(dispName));
        }
        const QString tid = item.value("id").toString();
        const bool isArchived = m_archivedThreads.contains(tid);
        const bool isPinned = m_pinnedThreads.contains(tid);
        const bool isRequest = item.value("is_request").toBool();
        const QString draft = m_drafts.value(tid).trimmed();
        const bool hasDraft = !draft.isEmpty();
        item.insert("archived", isArchived);
        item.insert("pinned", isPinned);
        item.insert("has_draft", hasDraft);
        item.insert("draft_text", draft);
        if (hasDraft) {
            item.insert("snippet", trKey("draftPrefix") + draft);
        } else if (item.contains("raw_snippet")) {
            item.insert("snippet", localizeThreadSnippet(item.value("raw_snippet").toString()));
        }
        item.insert("snippet_has_emoji", textHasEmojiGlyph(item.value("snippet").toString()));
        if (isRequest && !isArchived) {
            ++reqCount;
        }
        if (!isArchived && !isRequest) {
            totalUnread += item.value("unread_count").toInt();
            if (topName.isEmpty()) {
                topName = item.value("name").toString();
                topSnippet = item.value("snippet").toString();
            }
            if (item.value("online").toBool() && item.value("is_one_to_one").toBool() && nextOnline.size() < 16) {
                const QString fullName = item.value("name").toString().trimmed();
                const int spIdx = fullName.indexOf(' ');
                QVariantMap onItem;
                onItem.insert("id", tid);
                onItem.insert("name", fullName);
                onItem.insert("short_name", spIdx > 0 ? fullName.left(spIdx) : fullName);
                onItem.insert("initials", item.value("initials").toString());
                onItem.insert("avatar_url", item.value("avatar_url").toString());
                onItem.insert("avatar_bg", item.value("avatar_bg").toString());
                onItem.insert("encrypted", item.value("encrypted").toBool());
                nextOnline.append(onItem);
            }
        }
        if (m_showRequests) {
            if (!isRequest || isArchived) {
                continue;
            }
        } else if (m_showArchived) {
            if (!isArchived) {
                continue;
            }
        } else if (m_showUnreadOnly) {
            if (isArchived || isRequest || item.value("unread_count").toInt() <= 0) {
                continue;
            }
        } else {
            if (isArchived || isRequest) {
                continue;
            }
        }
        const QString parentKey = item.value("parent_thread_key").toString();
        if (!m_showRequests && !m_showArchived && q.isEmpty() && !parentKey.isEmpty()) {
            communityGroups[parentKey].append(item);
            continue;
        }
        const bool directMatch = q.isEmpty()
            || item.value("name").toString().toLower().contains(q)
            || item.value("snippet").toString().toLower().contains(q);
        const bool msgMatch = !q.isEmpty() && m_searchHitSnippets.contains(tid);
        if (directMatch || msgMatch) {
            if (!directMatch && msgMatch) {
                const QString matchedSnip = trKey("matchPrefix") + m_searchHitSnippets.value(tid);
                item.insert("snippet", matchedSnip);
                item.insert("snippet_has_emoji", textHasEmojiGlyph(matchedSnip));
            }
            if (isPinned) {
                pinned.append(item);
            } else {
                normal.append(item);
            }
        }
    }

    for (QHash<QString, QVariantList>::iterator it = communityGroups.begin(); it != communityGroups.end(); ++it) {
        QVariantList children = it.value();
        if (children.isEmpty()) {
            continue;
        }
        qSort(children.begin(), children.end(), threadLastActivityDesc);
        const QVariantMap latest = children.first().toMap();
        int sumUnread = 0;
        bool anyPinned = false;
        for (int j = 0; j < children.size(); ++j) {
            const QVariantMap ch = children.at(j).toMap();
            sumUnread += ch.value("unread_count").toInt();
            if (ch.value("pinned").toBool()) {
                anyPinned = true;
            }
        }
        const QString parentKey = it.key();
        const QVariantMap meta = folderMeta.value(parentKey);
        const QString customName = m_communityNames.value(parentKey).trimmed();
        QString folderName = !customName.isEmpty() ? customName : meta.value("name").toString().trimmed();
        const bool hasRealFolderName = !folderName.isEmpty() && !folderName.startsWith("Thread ");
        if (!hasRealFolderName && children.size() == 1) {
            const QVariantMap single = children.first().toMap();
            if (single.value("pinned").toBool()) {
                pinned.append(single);
            } else {
                normal.append(single);
            }
            continue;
        }
        if (!hasRealFolderName) {
            folderName = trKey("communityBadge");
        }
        const QString avatarUrl = meta.value("avatar_url").toString();
        QString initials = meta.value("initials").toString();
        if (initials.isEmpty()) {
            initials = folderName.left(1).toUpper();
        }
        QString avatarBg = meta.value("avatar_bg").toString();
        if (avatarBg.isEmpty()) {
            avatarBg = QString("#0084FF");
        }
        const QString latestName = latest.value("name").toString();
        const QString latestSnippet = latest.value("snippet").toString();
        const QString combinedSnippet = latestSnippet.isEmpty() ? latestName : (latestName + ": " + latestSnippet);

        QVariantMap folderItem;
        folderItem.insert("id", "community:" + parentKey);
        folderItem.insert("community_id", parentKey);
        folderItem.insert("is_community_folder", true);
        folderItem.insert("is_community", true);
        folderItem.insert("sub_count", children.size());
        folderItem.insert("name", folderName);
        folderItem.insert("avatar_url", avatarUrl);
        folderItem.insert("initials", initials);
        folderItem.insert("avatar_bg", avatarBg);
        folderItem.insert("snippet", combinedSnippet);
        folderItem.insert("snippet_has_emoji", textHasEmojiGlyph(combinedSnippet));
        folderItem.insert("unread_count", sumUnread);
        folderItem.insert("unread_label", sumUnread > 99 ? QString("99+") : (sumUnread > 0 ? QString::number(sumUnread) : QString()));
        folderItem.insert("last_activity_ms", latest.value("last_activity_ms"));
        folderItem.insert("timeLabel", latest.value("timeLabel"));
        folderItem.insert("encrypted", false);
        folderItem.insert("online", false);
        folderItem.insert("pinned", anyPinned);
        folderItem.insert("archived", false);
        folderItem.insert("has_draft", false);
        folderItem.insert("is_request", false);
        if (anyPinned) {
            pinned.append(folderItem);
        } else {
            normal.append(folderItem);
        }
    }

    qSort(pinned.begin(), pinned.end(), threadLastActivityDesc);
    qSort(normal.begin(), normal.end(), threadLastActivityDesc);

    QVariantList filtered;
    filtered.reserve(pinned.size() + normal.size());
    filtered.append(pinned);
    filtered.append(normal);
    if (filtered.isEmpty()) {
        m_threadsModel->clear();
    } else {
        int oldSize = m_threadsModel->size();
        int newSize = filtered.size();
        int common = qMin(oldSize, newSize);
        for (int i = 0; i < common; ++i) {
            if (m_threadsModel->value(i).toMap() != filtered.at(i).toMap()) {
                m_threadsModel->replace(i, filtered.at(i));
            }
        }
        if (newSize > oldSize) {
            m_threadsModel->append(filtered.mid(oldSize));
        } else if (newSize < oldSize) {
            for (int i = oldSize - 1; i >= newSize; --i) {
                m_threadsModel->removeAt(i);
            }
        }
    }

    if (reqCount != m_requestsCount) {
        m_requestsCount = reqCount;
        emit requestsChanged();
    }
    if (totalUnread != m_unreadTotal || topName != m_latestThreadName || topSnippet != m_latestThreadSnippet || nextOnline != m_onlineThreads) {
        m_unreadTotal = totalUnread;
        m_latestThreadName = topName;
        m_latestThreadSnippet = topSnippet;
        m_onlineThreads = nextOnline;
        emit threadsSummaryChanged();
    }
    if (!m_activeCommunityId.isEmpty()) {
        rebuildCommunityThreadsModel();
    }
}

void Backend::openThread(const QString &threadId, const QString &threadName, bool encrypted)
{
    if (!m_activeThreadId.isEmpty() && m_activeThreadId != threadId) {
        saveActiveThreadToCache();
    }
    if (m_messagePopupVisible && threadId == m_messagePopupThreadId) {
        dismissMessagePopup();
    }
    clearThreadNotification(threadId);
    m_activeThreadId = threadId;
    m_activeThreadName = threadName;
    m_expandedSystemRuns.clear();
    m_activeThreadAvatarUrl.clear();
    m_activeThreadInitials = threadName.trimmed().left(1).toUpper();
    if (m_activeThreadInitials.isEmpty()) {
        m_activeThreadInitials = "?";
    }
    m_activeThreadAvatarBg = "#0084FF";
    m_activeThreadOnline = false;
    m_activeThreadLastActiveMs = 0;
    m_activeThreadTypingText.clear();
    m_peerTypingTimer->stop();
    m_activeThreadEncrypted = encrypted;
    m_activeThreadCanCall = (threadId != QString("156025504001094"));
    m_activeThreadIsGroup = false;
    m_activeThreadIsRequest = false;
    m_activeThreadParticipants.clear();
    m_activeThreadPinnedId.clear();
    m_activeThreadPinnedText.clear();
    m_activeThreadPinnedSender.clear();
    m_activeThreadCustomEmoji.clear();
    m_activeThreadThemeFbid = 0;
    m_activeThreadDisappearingTtl = 0;
    m_activeThreadInviteLink.clear();
    m_activeThreadDescription.clear();
    m_activeThreadMemberCount = 0;
    m_activeThreadIsCommunity = false;
    m_highlightedMessageId.clear();
    m_highlightTimer->stop();
    m_activeThreadReadWatermarkMs = 0;
    m_activeThreadDeliveredWatermarkMs = 0;
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap t = m_allThreads.at(i).toMap();
        if (t.value("id").toString() == threadId) {
            const bool oneToOne = t.value("is_one_to_one", true).toBool();
            m_activeThreadCanCall = (threadId != QString("156025504001094")) && oneToOne;
            m_activeThreadIsGroup = (threadId != QString("156025504001094")) && !oneToOne;
            m_activeThreadIsRequest = t.value("is_request").toBool();
            m_activeThreadPinnedId = t.value("pinned_message_id").toString();
            m_activeThreadPinnedText = t.value("pinned_message_text").toString();
            m_activeThreadPinnedSender = t.value("pinned_message_sender").toString();
            m_activeThreadCustomEmoji = t.value("custom_emoji").toString();
            m_activeThreadThemeFbid = t.value("theme_fbid").toLongLong();
            m_activeThreadDisappearingTtl = t.value("disappearing_ttl").toLongLong();
            m_activeThreadInviteLink = t.value("invite_link").toString();
            m_activeThreadDescription = t.value("description").toString();
            m_activeThreadMemberCount = t.value("member_count").toInt();
            m_activeThreadIsCommunity = t.value("is_community").toBool();
            m_activeThreadReadWatermarkMs = t.value("read_watermark_ms").toLongLong();
            m_activeThreadDeliveredWatermarkMs = t.value("delivered_watermark_ms").toLongLong();
            m_activeThreadOnline = t.value("online").toBool();
            m_activeThreadLastActiveMs = t.value("last_active_ms").toLongLong();
            m_activeThreadAvatarUrl = t.value("avatar_url").toString();
            const QString init = t.value("initials").toString();
            if (!init.isEmpty()) {
                m_activeThreadInitials = init;
            }
            const QString bg = t.value("avatar_bg").toString();
            if (!bg.isEmpty()) {
                m_activeThreadAvatarBg = bg;
            }
            break;
        }
    }
    m_hasMoreHistory = !encrypted || m_historyEnrolled;
    m_chatError.clear();
    m_typingTimer->stop();
    m_typingActive = false;
    clearReplyTarget();
    m_messagesRebuildTimer->stop();
    m_rawMessages.clear();
    m_lastBuiltRows.clear();
    m_messageIds.clear();
    bool cacheHit = false;
    bool restoredBuiltRows = false;
    if (m_threadMsgCache.contains(threadId)) {
        const CachedThreadMessages cached = m_threadMsgCache.value(threadId);
        if (!cached.rawMessages.isEmpty()) {
            m_rawMessages = cached.rawMessages;
            m_lastBuiltRows = cached.builtRows;
            m_messageIds = cached.messageIds;
            m_activeThreadParticipants = cached.participants;
            ++m_participantsVersion;
            m_hasMoreHistory = cached.hasMoreHistory;
            m_threadMsgCacheOrder.removeAll(threadId);
            m_threadMsgCacheOrder.append(threadId);
            cacheHit = true;
            restoredBuiltRows = !cached.builtRows.isEmpty();
        }
    }
    bool mergedPending = false;
    for (QHash<QString, QVariantMap>::const_iterator it = m_pendingMedia.constBegin(); it != m_pendingMedia.constEnd(); ++it) {
        if (it.value().value("thread_id").toString() == threadId) {
            if (insertOrUpdateRawMessage(it.value())) {
                mergedPending = true;
            }
        }
    }
    if (restoredBuiltRows && !mergedPending) {
        m_messagesModel->clear();
        m_messagesModel->append(m_lastBuiltRows);
    } else {
        if (!cacheHit) {
            m_messagesModel->clear();
        }
        if (!m_rawMessages.isEmpty()) {
            rebuildMessagesModel();
        }
    }
    emit activeThreadChanged();

    if (!cacheHit) {
        setBusy(true);
    }
    QNetworkReply *reply = getRequest("/threads/" + threadId + "/messages");
    reply->setProperty("chatSerial", QVariant::fromValue<qulonglong>(++m_chatRequestSerial));
    reply->setProperty("chatThreadId", threadId);
    connect(reply, SIGNAL(finished()), this, SLOT(onMessagesFinished()));

    if (m_activeThreadIsGroup) {
        fetchActiveThreadParticipants();
    }
}

QString Backend::loadOlderMessages()
{
    if (m_activeThreadId.isEmpty() || m_busy || !m_hasMoreHistory) {
        return QString();
    }
    m_chatError.clear();
    emit activeThreadChanged();
    setBusy(true);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/history", QVariantMap());
    reply->setProperty("chatSerial", QVariant::fromValue<qulonglong>(++m_chatRequestSerial));
    reply->setProperty("chatThreadId", m_activeThreadId);
    connect(reply, SIGNAL(finished()), this, SLOT(onHistoryFinished()));
    return QString::number(m_chatRequestSerial);
}

void Backend::reconnectE2EE()
{
    if (!m_loggedIn) {
        return;
    }
    QNetworkReply *reply = postJson("/e2ee/reconnect", QVariantMap());
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
}

void Backend::restoreHistoryPin(const QString &pin)
{
    if (m_pinBusy) {
        return;
    }
    if (!m_loggedIn) {
        m_pinError = trKey("toastLoginFirst");
        emit stateChanged();
        emit toast(m_pinError);
        return;
    }
    if (m_historyEnrolled) {
        emit toast(trKey("e2eeAlreadyUnlocked"));
        return;
    }
    QString trimmed = pin.trimmed();
    if (trimmed.length() != 6) {
        m_pinError = trKey("toastPinLength");
        emit stateChanged();
        emit toast(m_pinError);
        return;
    }
    m_pinError.clear();
    m_pinBusy = true;
    emit stateChanged();
    QVariantMap body;
    body.insert("pin", trimmed);
    QNetworkReply *reply = postJson("/e2ee/pin", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onPinFinished()));
}

void Backend::onPinFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    m_pinBusy = false;
    emit stateChanged();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[e2ee/pin] failed:" << err;
        }
        const QString lower = err.toLower();
        if (lower.contains("wait until e2ee") || lower.contains("not connected")) {
            m_pinError = trKey("toastPinNotReady");
        } else if (lower.contains("wrong pin")
                   || lower.contains("pin backup locked")
                   || lower.contains("too many requests")
                   || lower.contains("security check")
                   || lower.contains("no encrypted backup")
                   || lower.contains("already unlocked")) {
            m_pinError = err;
        } else {
            m_pinError = trKey("toastPinFailed");
        }
        emit stateChanged();
        emit toast(m_pinError);
        return;
    }
    m_pinError.clear();
    applyStatusMap(v.toMap());
    emit pinSucceeded();
    emit toast(trKey("toastE2eeUnlocked"));

    if (!m_activeThreadId.isEmpty() && m_activeThreadEncrypted) {
        openThread(m_activeThreadId, m_activeThreadName, true);
    }
}

void Backend::fetchLogs()
{
    if (!m_daemonReady) {
        return;
    }
    QNetworkReply *reply = getRequest("/logs");
    connect(reply, SIGNAL(finished()), this, SLOT(onLogsFinished()));
}

void Backend::onLogsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    QString daemonLogs;
    if (!v.isValid() || v.type() != QVariant::Map) {
        daemonLogs = "Failed to fetch logs: " + err;
    } else {
        daemonLogs = v.toMap().value("logs").toString();
        if (daemonLogs.isEmpty()) {
            daemonLogs = "(no logs yet)";
        }
    }

    QString headlessHeader = QString("[Headless] running=%1\n").arg(isHeadlessRunning() ? "true" : "false");
    QFile hf(QDir::homePath() + "/headless.log");
    if (hf.open(QIODevice::ReadOnly | QIODevice::Text)) {
        const qint64 sz = hf.size();
        if (sz > 3072) {
            hf.seek(sz - 3072);
        }
        const QString hTail = QString::fromUtf8(hf.readAll()).trimmed();
        if (!hTail.isEmpty()) {
            headlessHeader += hTail + "\n";
        }
    }
    m_debugLogs = headlessHeader + "\n[Daemon]\n" + daemonLogs;
    emit logsChanged();
}

void Backend::checkForUpdates(bool manual)
{
    if (!m_daemonReady || m_updateChecking) {
        return;
    }
    m_updateChecking = true;
    m_updateManualCheck = manual;
    if (manual) {
        m_updateStatusText = trKey("checkingUpdates");
    }
    emit updateChanged();

    const QString encVer = QString::fromUtf8(QUrl::toPercentEncoding(m_appVersion));
    const QString path = QString("/update/check?current=%1&force=%2").arg(encVer, manual ? "1" : "0");
    QNetworkReply *reply = getRequest(path);
    connect(reply, SIGNAL(finished()), this, SLOT(onUpdateCheckFinished()));
}

void Backend::onUpdateCheckFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    m_updateChecking = false;

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (m_updateManualCheck) {
            m_updateStatusText = err.isEmpty() ? "Update check failed" : err;
            emit toast(m_updateStatusText);
        }
        emit updateChanged();
        return;
    }

    const QVariantMap map = v.toMap();
    m_updateVersion = map.value("latest_version").toString();
    m_updateAvailable = map.value("has_update").toBool();
    m_updateChangelog = map.value("changelog").toString();
    m_updateChangelogHtml = map.value("changelog_html").toString();
    m_updateReleaseUrl = map.value("release_url").toString();
    m_updateDownloadedPath = map.value("downloaded_path").toString();

    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("update/lastCheckEpoch", qint64(QDateTime::currentMSecsSinceEpoch() / 1000));

    if (!m_updateDownloadedPath.isEmpty()) {
        m_updateStatusText = trKey("updateSaved") + ": " + m_updateDownloadedPath;
    } else if (m_updateAvailable) {
        m_updateStatusText = trKey("updateAvailableTitle") + " v" + m_updateVersion;
    } else {
        m_updateStatusText = trKey("upToDate") + " (v" + m_appVersion + ")";
    }
    emit updateChanged();
}

void Backend::downloadUpdate()
{
    if (!m_daemonReady || m_updateDownloading) {
        return;
    }
    m_updateDownloading = true;
    m_updateProgress = 0;
    m_updateStatusText = trKey("updateDownloading");
    emit updateChanged();

    QVariantMap body;
    body.insert("current", m_appVersion);
    QNetworkReply *reply = postJson("/update/download", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onUpdateDownloadFinished()));
}

void Backend::onUpdateDownloadFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        m_updateDownloading = false;
        if (!err.isEmpty()) {
            m_updateStatusText = err;
            emit toast(err);
        }
        emit updateChanged();
        return;
    }

    const QVariantMap map = v.toMap();
    const QString saved = map.value("downloaded_path").toString();
    if (!saved.isEmpty()) {
        m_updateDownloading = false;
        m_updateProgress = 100;
        m_updateDownloadedPath = saved;
        m_updateStatusText = trKey("updateSaved") + ": " + saved;
        emit updateChanged();
    }
}

void Backend::dismissUpdateBanner()
{
    if (m_updateVersion.isEmpty()) {
        return;
    }
    m_dismissedUpdateVersion = m_updateVersion;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("update/dismissedVersion", m_dismissedUpdateVersion);
    emit updateChanged();
}

void Backend::closeThread()
{
    cancelVoiceRecord();
    m_typingTimer->stop();
    if (m_typingActive && !m_activeThreadId.isEmpty()) {
        m_typingActive = false;
        QVariantMap body;
        body.insert("typing", false);
        QNetworkReply *r = postJson("/threads/" + m_activeThreadId + "/typing", body);
        connect(r, SIGNAL(finished()), r, SLOT(deleteLater()));
    }
    clearReplyTarget();
    ++m_chatRequestSerial;
    setBusy(false);
    m_activeThreadId.clear();
    m_activeThreadName.clear();
    m_activeThreadAvatarUrl.clear();
    m_activeThreadInitials.clear();
    m_activeThreadAvatarBg.clear();
    m_activeThreadOnline = false;
    m_activeThreadLastActiveMs = 0;
    m_activeThreadTypingText.clear();
    m_peerTypingTimer->stop();
    m_chatError.clear();
    m_activeThreadEncrypted = false;
    m_activeThreadCanCall = false;
    m_activeThreadIsGroup = false;
    m_activeThreadIsRequest = false;
    m_activeThreadParticipants.clear();
    m_activeThreadPinnedId.clear();
    m_activeThreadPinnedText.clear();
    m_activeThreadPinnedSender.clear();
    m_activeThreadCustomEmoji.clear();
    m_activeThreadThemeFbid = 0;
    m_activeThreadDisappearingTtl = 0;
    m_activeThreadInviteLink.clear();
    m_activeThreadDescription.clear();
    m_activeThreadMemberCount = 0;
    m_activeThreadIsCommunity = false;
    m_highlightedMessageId.clear();
    m_highlightTimer->stop();
    m_activeThreadReadWatermarkMs = 0;
    m_activeThreadDeliveredWatermarkMs = 0;
    m_hasMoreHistory = false;
    saveActiveThreadToCache();
    m_messagesRebuildTimer->stop();
    m_rawMessages.clear();
    m_lastBuiltRows.clear();
    m_expandedSystemRuns.clear();
    m_messagesModel->clear();
    m_messageIds.clear();
    emit activeThreadChanged();
}

void Backend::onMessagesFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    if (reply->property("chatSerial").toULongLong() != m_chatRequestSerial ||
        reply->property("chatThreadId").toString() != m_activeThreadId) {
        return;
    }
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[messages] failed:" << err;
            m_chatError = trKey("toastMessagesFailed");
            emit activeThreadChanged();
            emit toast(m_chatError);
        }
        return;
    }
    QVariantMap payload = v.toMap();
    m_hasMoreHistory = payload.value("has_more").toBool();
    emit activeThreadChanged();

    QVariantList list = payload.value("messages").toList();
    bool anyChanged = false;
    QHash<QString, int> curIdxById;
    if (!m_rawMessages.isEmpty()) {
        curIdxById.reserve(m_rawMessages.size());
        for (int ci = 0; ci < m_rawMessages.size(); ++ci) {
            const QString cid = m_rawMessages.at(ci).value("id").toString();
            if (!cid.isEmpty()) {
                curIdxById.insert(cid, ci);
            }
        }
    }
    for (int i = list.size() - 1; i >= 0; --i) {
        const QVariantMap raw = list.at(i).toMap();
        const QString rid = raw.value("id").toString();
        const QHash<QString, int>::const_iterator hit = curIdxById.constFind(rid);
        if (hit != curIdxById.constEnd()) {
            const QVariantMap &cur = m_rawMessages.at(hit.value());
            const QString rawKind = raw.value("kind").toString();
            const bool likelySame = (raw.value("text").toString() == cur.value("text").toString() || rawKind == "unsent")
                && (rawKind == cur.value("kind").toString() || rawKind.isEmpty())
                && (raw.value("image_path").toString().isEmpty() == cur.value("image_url").toString().isEmpty())
                && (raw.value("link_image_path").toString().isEmpty() == cur.value("link_image_url").toString().isEmpty())
                && (raw.value("file_path").toString() == cur.value("file_path").toString())
                && (raw.value("link_url").toString() == cur.value("link_url").toString())
                && (raw.value("link_title").toString() == cur.value("link_title").toString())
                && (raw.value("reactions").toMap() == cur.value("reactions_map").toMap())
                && (raw.value("poll_id").toLongLong() == cur.value("poll_id").toLongLong())
                && (raw.value("poll_options").toList().size() == cur.value("poll_options").toList().size())
                && (raw.value("sender_name").toString() == cur.value("raw_sender_name").toString());
            if (likelySame && raw.value("poll_id").toLongLong() == 0 && raw.value("suggestions").toList().isEmpty()) {
                continue;
            }
        }
        if (insertOrUpdateRawMessage(raw)) {
            anyChanged = true;
            curIdxById.clear();
        }
    }
    if (anyChanged) {
        rebuildMessagesModel();
        emit activeThreadChanged();
    }
    saveActiveThreadToCache();
    if (!list.isEmpty() && m_appFullscreen && !m_appLocked && !m_appAsleep && isDeviceUnlocked() && !m_activeThreadIsRequest) {
        QNetworkReply *readReply = postJson("/threads/" + m_activeThreadId + "/read", QVariantMap());
        connect(readReply, SIGNAL(finished()), readReply, SLOT(deleteLater()));
    }
}

void Backend::onHistoryFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    const quint64 requestSerial = reply->property("chatSerial").toULongLong();
    const QString requestId = QString::number(requestSerial);
    if (requestSerial != m_chatRequestSerial ||
        reply->property("chatThreadId").toString() != m_activeThreadId) {
        emit historyPageFinished(requestId, false);
        return;
    }
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[history] failed:" << err;
            emit toast(trKey("toastHistoryFailed"));
        }
        emit historyPageFinished(requestId, false);
        return;
    }
    QVariantMap payload = v.toMap();
    m_hasMoreHistory = payload.value("has_more").toBool();
    emit activeThreadChanged();

    int beforeCount = m_rawMessages.size();
    QVariantList list = payload.value("messages").toList();
    bool anyChanged = false;
    for (int i = list.size() - 1; i >= 0; --i) {
        if (insertOrUpdateRawMessage(list.at(i).toMap())) {
            anyChanged = true;
        }
    }
    if (anyChanged) {
        rebuildMessagesModel();
        emit activeThreadChanged();
    }
    saveActiveThreadToCache();
    if (m_rawMessages.size() == beforeCount && !m_hasMoreHistory) {
        emit toast(trKey("toastNoOlderMessages"));
    }
    emit historyPageFinished(requestId, true);
}

void Backend::sendMessage(const QString &text)
{
    sendMessageWithMentions(text, QVariantList());
}

void Backend::sendMessageWithMentions(const QString &text, const QVariantList &mentions)
{
    QString trimmed = text.trimmed();
    if (trimmed.isEmpty() || m_activeThreadId.isEmpty()) {
        return;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    if (m_lastSendMs > 0 && (nowMs - m_lastSendMs) < 600 &&
        m_lastSendThreadId == m_activeThreadId &&
        m_lastSendText == trimmed &&
        m_lastSendReplyTo == m_replyToId) {
        return;
    }
    const QString replyToId = m_replyToId;
    const QString replyToSender = m_replyToSender;
    const QString replyToText = m_replyToText;
    m_lastSendThreadId = m_activeThreadId;
    m_lastSendText = trimmed;
    m_lastSendReplyTo = replyToId;
    m_lastSendMs = nowMs;
    m_typingTimer->stop();
    m_typingActive = false;
    m_chatError.clear();
    QVariantMap body;
    body.insert("text", trimmed);
    if (!replyToId.isEmpty()) {
        body.insert("reply_to_id", replyToId);
        clearReplyTarget();
    } else {
        emit activeThreadChanged();
    }
    if (!mentions.isEmpty()) {
        QVariantList normalizedMentions;
        int searchFrom = 0;
        const int leadTrim = text.indexOf(trimmed);
        for (int i = 0; i < mentions.size(); ++i) {
            QVariantMap m = mentions.at(i).toMap();
            const QString token = m.value("token").toString();
            if (!token.isEmpty()) {
                const int idx = trimmed.indexOf(token, searchFrom);
                if (idx < 0) {
                    continue;
                }
                m.insert("offset", idx);
                m.insert("length", token.length());
                m.remove("token");
                searchFrom = idx + token.length();
                normalizedMentions.append(m);
            } else {
                const int rawOff = m.value("offset").toInt();
                const int len = m.value("length").toInt();
                const int adj = rawOff - (leadTrim > 0 ? leadTrim : 0);
                if (adj >= 0 && len > 0 && adj + len <= trimmed.length()) {
                    m.insert("offset", adj);
                    normalizedMentions.append(m);
                }
            }
        }
        if (!normalizedMentions.isEmpty()) {
            body.insert("mentions", normalizedMentions);
        }
    }
    const QString pendingId = QString("pending_%1").arg(nowMs);
    QVariantMap pendingMsg;
    pendingMsg.insert("id", pendingId);
    pendingMsg.insert("thread_id", m_activeThreadId.toLongLong());
    pendingMsg.insert("sender_id", m_userId.toLongLong());
    pendingMsg.insert("sender_name", m_userName);
    pendingMsg.insert("kind", QString("text"));
    pendingMsg.insert("text", trimmed);
    if (!replyToId.isEmpty()) {
        pendingMsg.insert("reply_to_id", replyToId);
        pendingMsg.insert("reply_to_sender", replyToSender);
        pendingMsg.insert("reply_to_text", replyToText);
    }
    pendingMsg.insert("is_self", true);
    pendingMsg.insert("timestamp_ms", nowMs);
    appendOrPrependMessage(pendingMsg, true);
    emit messageSent();

    if (!m_connected) {
        QVariantMap item;
        item.insert("id", pendingId);
        item.insert("thread_id", m_activeThreadId);
        item.insert("text", trimmed);
        if (!replyToId.isEmpty()) {
            item.insert("reply_to_id", replyToId);
        }
        if (!mentions.isEmpty()) {
            item.insert("mentions", mentions);
        }
        item.insert("timestamp_ms", nowMs);
        m_outboxQueue.append(item);
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("outbox/queue", m_outboxQueue);
        settings.sync();
        emit toast(trKey("queuedOffline"));
        return;
    }

    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/send", body);
    reply->setProperty("send_thread_id", m_activeThreadId);
    reply->setProperty("send_text", trimmed);
    reply->setProperty("send_reply_to", replyToId);
    reply->setProperty("send_pending_id", pendingId);
    connect(reply, SIGNAL(finished()), this, SLOT(onSendFinished()));
}

void Backend::sendQuickEmoji(const QString &emoji, int hotSize)
{
    const QString trimmed = emoji.trimmed();
    if (trimmed.isEmpty() || m_activeThreadId.isEmpty()) {
        return;
    }
    m_typingTimer->stop();
    m_typingActive = false;
    m_chatError.clear();
    emit activeThreadChanged();
    QVariantMap body;
    body.insert("text", trimmed);
    if (hotSize > 0) {
        body.insert("hot_emoji_size", hotSize);
    }
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/send", body);
    reply->setProperty("send_thread_id", m_activeThreadId);
    reply->setProperty("send_text", trimmed);
    connect(reply, SIGNAL(finished()), this, SLOT(onSendFinished()));
}

QVariantList Backend::messageReactionDetails(const QString &messageId) const
{
    const QString target = messageId.trimmed();
    QVariantList out;
    if (target.isEmpty()) {
        return out;
    }
    QVariantMap rmap;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        if (m_rawMessages.at(i).value("id").toString() == target) {
            rmap = m_rawMessages.at(i).value("reactions_map").toMap();
            break;
        }
    }
    if (rmap.isEmpty()) {
        return out;
    }
    for (QVariantMap::const_iterator it = rmap.constBegin(); it != rmap.constEnd(); ++it) {
        const QString uid = it.key();
        const QString emoji = it.value().toString();
        if (emoji.isEmpty()) {
            continue;
        }
        const bool isSelf = (!m_userId.isEmpty() && uid == m_userId);
        QString name;
        if (isSelf) {
            name = m_userName.isEmpty() ? trKey("youWord") : m_userName;
        } else {
            for (int pi = 0; pi < m_activeThreadParticipants.size(); ++pi) {
                const QVariantMap pm = m_activeThreadParticipants.at(pi).toMap();
                if (pm.value("id").toString() == uid) {
                    name = pm.value("nickname").toString().trimmed();
                    if (name.isEmpty()) {
                        name = pm.value("name").toString().trimmed();
                    }
                    break;
                }
            }
            if (name.isEmpty() && !m_activeThreadIsGroup && !m_activeThreadName.isEmpty()) {
                name = m_activeThreadName;
            }
            if (name.isEmpty()) {
                name = uid;
            }
        }
        QVariantMap row;
        row.insert("sender_id", uid);
        row.insert("sender_name", name);
        row.insert("emoji", emoji);
        row.insert("is_self", isSelf);
        if (isSelf) {
            out.prepend(row);
        } else {
            out.append(row);
        }
    }
    return out;
}

QVariantMap Backend::nextAudioMessage(const QString &currentPath) const
{
    const QString cur = currentPath.trimmed();
    if (cur.isEmpty()) {
        return QVariantMap();
    }
    int foundIdx = -1;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        if (m_rawMessages.at(i).value("file_path").toString().trimmed() == cur) {
            foundIdx = i;
            break;
        }
    }
    if (foundIdx <= 0) {
        return QVariantMap();
    }
    for (int j = foundIdx - 1; j >= 0; --j) {
        const QVariantMap &msg = m_rawMessages.at(j);
        const QString fp = msg.value("file_path").toString().trimmed();
        if (fp.isEmpty()) {
            continue;
        }
        const QString kind = msg.value("kind").toString().toLower();
        const QString mime = msg.value("file_mime").toString().toLower();
        const QString name = msg.value("file_name").toString().toLower();
        const QString lowerPath = fp.toLower();
        const bool isAudio = (kind == "audio" || kind == "voice" || mime.startsWith("audio/")
            || name.endsWith(".m4a") || name.endsWith(".ogg") || name.endsWith(".mp3")
            || name.endsWith(".wav") || name.endsWith(".aac") || name.endsWith(".opus")
            || lowerPath.endsWith(".m4a") || lowerPath.endsWith(".ogg") || lowerPath.endsWith(".mp3")
            || lowerPath.endsWith(".wav") || lowerPath.endsWith(".aac") || lowerPath.endsWith(".opus"));
        if (isAudio) {
            QVariantMap res;
            res.insert("file_path", fp);
            res.insert("file_name", msg.value("file_name").toString());
            return res;
        }
    }
    return QVariantMap();
}

void Backend::retryFailedMessage(const QString &localId)
{
    const QString id = localId.trimmed();
    if (id.isEmpty() || m_activeThreadId.isEmpty()) {
        return;
    }
    QVariantMap media = m_pendingMedia.value(id);
    if (!media.isEmpty()) {
        if (media.value("thread_id").toString() != m_activeThreadId || !media.value("send_failed").toBool())
            return;
        if (!m_connected) {
            emit toast(trKey("toastSendMediaFailed"));
            return;
        }
        if (!QFileInfo(media.value("upload_path").toString()).isFile()) {
            emit toast(trKey("toastFileNotFound"));
            return;
        }
        media.insert("send_failed", false);
        media.insert("media_sending", true);
        m_pendingMedia.insert(id, media);
        insertOrUpdateRawMessage(media);
        setBusy(true);
        m_chatError.clear();
        emit activeThreadChanged();
        rebuildMessagesModel();
        startMediaUpload(QStringList() << id);
        return;
    }
    QString origText;
    QString origReplyTo;
    bool found = false;
    for (int i = 0; i < m_rawMessages.size(); ++i) {
        const QVariantMap &msg = m_rawMessages.at(i);
        if (msg.value("id").toString() == id && msg.value("send_failed").toBool()) {
            origText = msg.value("text").toString().trimmed();
            origReplyTo = msg.value("reply_to_id").toString();
            m_rawMessages.removeAt(i);
            m_messageIds.remove(id);
            found = true;
            break;
        }
    }
    if (!found || origText.isEmpty()) {
        return;
    }
    rebuildMessagesModel();
    m_chatError.clear();
    emit activeThreadChanged();

    QVariantMap body;
    body.insert("text", origText);
    if (!origReplyTo.isEmpty()) {
        body.insert("reply_to_id", origReplyTo);
    }
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/send", body);
    reply->setProperty("send_thread_id", m_activeThreadId);
    reply->setProperty("send_text", origText);
    reply->setProperty("send_reply_to", origReplyTo);
    connect(reply, SIGNAL(finished()), this, SLOT(onSendFinished()));
}

void Backend::onSendFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    const QString outboxId = reply->property("send_outbox_id").toString();
    const QString pendingId = reply->property("send_pending_id").toString();
    const QString origTid = reply->property("send_thread_id").toString();
    const int httpStatus = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    if (!outboxId.isEmpty()) {
        m_outboxFlushing = false;
        const bool transientFail = (!v.isValid() || v.type() != QVariant::Map) && (httpStatus == 0 || httpStatus >= 500 || !m_connected);
        if (transientFail) {
            return;
        }
        for (int i = m_outboxQueue.size() - 1; i >= 0; --i) {
            if (m_outboxQueue.at(i).toMap().value("id").toString() == outboxId) {
                m_outboxQueue.removeAt(i);
            }
        }
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("outbox/queue", m_outboxQueue);
        settings.sync();
        if (!m_outboxQueue.isEmpty() && m_connected) {
            QTimer::singleShot(250, this, SLOT(flushOutboxQueue()));
        }
    }
    bool removedPending = false;
    if (!pendingId.isEmpty()) {
        for (int i = m_rawMessages.size() - 1; i >= 0; --i) {
            if (m_rawMessages.at(i).value("id").toString() == pendingId) {
                m_rawMessages.removeAt(i);
                removedPending = true;
            }
        }
        m_messageIds.remove(pendingId);
    }
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[send] failed:" << err;
        }
        const QString origText = reply->property("send_text").toString();
        const QString origReplyTo = reply->property("send_reply_to").toString();
        if (!origText.isEmpty() && origTid == m_activeThreadId) {
            const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
            QVariantMap failedMsg;
            failedMsg.insert("id", QString("failed_%1").arg(nowMs));
            failedMsg.insert("thread_id", origTid.toLongLong());
            failedMsg.insert("sender_id", m_userId.toLongLong());
            failedMsg.insert("sender_name", m_userName);
            failedMsg.insert("kind", QString("text"));
            failedMsg.insert("text", origText);
            if (!origReplyTo.isEmpty()) {
                failedMsg.insert("reply_to_id", origReplyTo);
            }
            failedMsg.insert("is_self", true);
            failedMsg.insert("send_failed", true);
            failedMsg.insert("timestamp_ms", nowMs);
            appendOrPrependMessage(failedMsg, true);
            if (pendingId.isEmpty()) {
                emit messageSent();
            }
        } else if (removedPending) {
            rebuildMessagesModel();
        }
        if (origTid == m_activeThreadId) {
            m_chatError = trKey("toastSendFailed");
            emit activeThreadChanged();
        }
        emit toast(trKey("toastSendFailed"));
        return;
    }
    QVariantMap sentMsg = v.toMap();
    if (!insertOrUpdateRawMessage(sentMsg) && removedPending) {
        rebuildMessagesModel();
    } else {
        rebuildMessagesModel();
    }
    if (m_hub && !origTid.isEmpty()) {
        const QString preview = sentMsg.value("text").toString().trimmed();
        const qint64 ts = sentMsg.value("timestamp_ms").toLongLong();
        m_hub->noteOutgoing(origTid, preview.isEmpty() ? trKey("sentAMessage") : preview, ts);
    }
    if (pendingId.isEmpty()) {
        emit messageSent();
    }
}

void Backend::sendMedia(const QString &filePath)
{
    sendMediaWithCaption(filePath, QString());
}

void Backend::sendMediaWithCaption(const QString &filePath, const QString &caption)
{
    queueMedia(QStringList() << filePath, caption, m_compressImages);
}

void Backend::queueMedia(const QStringList &paths, const QString &caption, bool compress, qint64 voiceMs)
{
    if (m_activeThreadId.isEmpty())
        return;
    QStringList ids;
    const qint64 now = QDateTime::currentMSecsSinceEpoch();
    foreach (const QString &input, paths) {
        const QString path = input.trimmed();
        if (path.isEmpty())
            continue;
        const QString local = path.startsWith("file://") ? QUrl::fromEncoded(path.toUtf8()).toLocalFile() : path;
        const QFileInfo info(local);
        const QString ext = info.suffix().toLower();
        const bool photo = ext == "jpg" || ext == "jpeg" || ext == "png" || ext == "gif"
            || ext == "webp" || ext == "bmp";
        const QString id = "pending_media_" + QUuid::createUuid().toString();
        QVariantMap row;
        row.insert("id", id);
        row.insert("thread_id", m_activeThreadId);
        row.insert("sender_id", m_userId);
        row.insert("sender_name", m_userName);
        row.insert("is_self", true);
        row.insert("media_sending", true);
        row.insert("timestamp_ms", now + ids.size());
        row.insert("text", caption.trimmed());
        row.insert("upload_path", local);
        row.insert("compress", compress);
        if (photo) {
            row.insert("kind", ext == "gif" ? "gif" : "image");
            row.insert("image_path", local);
        } else {
            row.insert("kind", voiceMs > 0 ? "voice" : "file");
            row.insert("file_path", local);
            row.insert("file_name", info.fileName());
            row.insert("file_size", info.size());
            row.insert("audio_duration_ms", voiceMs);
        }
        ids.append(id);
        m_pendingMedia.insert(id, row);
        insertOrUpdateRawMessage(row);
    }
    if (ids.isEmpty())
        return;
    setBusy(true);
    m_chatError.clear();
    emit activeThreadChanged();
    rebuildMessagesModel();
    emit messageSent();
    startMediaUpload(ids);
}

void Backend::startMediaUpload(QStringList ids)
{
    const QString id = ids.takeFirst();
    const QVariantMap row = m_pendingMedia.value(id);
    if (row.isEmpty())
        return;
    const QString tid = row.value("thread_id").toString();
    QVariantMap body;
    body.insert("path", row.value("upload_path"));
    if (row.value("kind").toString() == "voice") {
        body.insert("is_voice", true);
        body.insert("duration_ms", row.value("audio_duration_ms"));
    } else if (row.value("compress").toBool()) {
        body.insert("compress", true);
    }
    if (!row.value("text").toString().isEmpty())
        body.insert("caption", row.value("text"));
    QNetworkReply *reply = postJson("/threads/" + tid + "/send-media", body);
    reply->setProperty("media_id", id);
    reply->setProperty("media_remaining", ids);
    if (row.value("kind").toString() == "voice")
        reply->setProperty("voice_path", row.value("upload_path"));
    connect(reply, SIGNAL(finished()), this, SLOT(onSendMediaFinished()));
}

void Backend::openMediaPreview(const QString &filePath)
{
    QString clean = filePath.trimmed();
    if (clean.startsWith("file://")) {
        clean = QUrl::fromEncoded(clean.toUtf8()).toLocalFile();
    }
    ++m_mediaPreviewRevision;
    m_mediaPreviewPath = clean;
    m_mediaPreviewBusy = false;
    emit mediaPreviewChanged();
}

void Backend::rotatePreviewImage()
{
    if (!m_daemonReady || m_mediaPreviewPath.isEmpty() || m_mediaPreviewBusy) {
        return;
    }
    m_mediaPreviewBusy = true;
    emit mediaPreviewChanged();
    QVariantMap body;
    body.insert("path", m_mediaPreviewPath);
    QNetworkReply *reply = postJson("/media/rotate", body);
    reply->setProperty("preview_revision", QVariant::fromValue(m_mediaPreviewRevision));
    connect(reply, SIGNAL(finished()), this, SLOT(onRotatePhotoFinished()));
}

void Backend::onRotatePhotoFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    if (reply->property("preview_revision").toULongLong() != m_mediaPreviewRevision) {
        return;
    }
    m_mediaPreviewBusy = false;
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (v.isValid() && v.type() == QVariant::Map) {
        const QString outPath = v.toMap().value("path").toString().trimmed();
        if (!outPath.isEmpty()) {
            m_mediaPreviewPath = outPath;
        }
    } else if (!err.isEmpty()) {
        emit toast(err);
    }
    emit mediaPreviewChanged();
}

void Backend::sendMediaBatch(const QStringList &filePaths)
{
    queueMedia(filePaths, QString(), m_compressImages);
}

void Backend::sendMediaSelection(const QStringList &filePaths, const QString &caption, bool compress)
{
    queueMedia(filePaths, caption, compress);
}

void Backend::onSendMediaFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply)
        return;
    reply->deleteLater();
    const QString voice = reply->property("voice_path").toString();
    const QString id = reply->property("media_id").toString();
    if (!m_pendingMedia.contains(id))
        return;
    const QString tid = m_pendingMedia.value(id).value("thread_id").toString();
    const QStringList remaining = reply->property("media_remaining").toStringList();
    QString err;
    const QVariantMap sentMedia = parseJsonReply(reply, &err).toMap();
    const bool ok = !sentMedia.value("id").toString().isEmpty();
    if (!ok) {
        QVariantMap row = m_pendingMedia.value(id);
        row.insert("media_sending", false);
        row.insert("send_failed", true);
        m_pendingMedia.insert(id, row);
        if (tid == m_activeThreadId)
            insertOrUpdateRawMessage(row);
    } else {
        if (!voice.isEmpty()) {
            QFile::remove(voice + ".pcm.wav");
            QFile::remove(voice);
        }
        m_pendingMedia.remove(id);
        if (tid == m_activeThreadId) {
            for (int i = m_rawMessages.size() - 1; i >= 0; --i) {
                if (m_rawMessages.at(i).value("id").toString() == id) {
                    m_rawMessages.removeAt(i);
                    break;
                }
            }
            m_messageIds.remove(id);
        }
    }
    if (tid == m_activeThreadId) {
        if (ok)
            insertOrUpdateRawMessage(sentMedia);
        rebuildMessagesModel();
    }
    bool uploading = false;
    for (QHash<QString, QVariantMap>::const_iterator it = m_pendingMedia.constBegin(); it != m_pendingMedia.constEnd(); ++it) {
        if (it.value().value("media_sending").toBool()) {
            uploading = true;
            break;
        }
    }
    if (!uploading)
        setBusy(false);
    if (!ok) {
        if (!err.isEmpty())
            qWarning() << "[send-media] failed:" << err;
        if (tid == m_activeThreadId) {
            m_chatError = trKey("toastSendMediaFailed");
            emit activeThreadChanged();
        }
        emit toast(trKey("toastSendMediaFailed"));
    } else if (m_hub) {
        const QString fname = sentMedia.value("file_name").toString().trimmed();
        const QString preview = !sentMedia.value("image_path").toString().isEmpty()
            ? QString("[Photo]")
            : (fname.isEmpty() ? QString("[Attachment]") : (QString("[") + fname + QString("]")));
        m_hub->noteOutgoing(tid, preview, sentMedia.value("timestamp_ms").toLongLong());
    }
    if (!remaining.isEmpty()) {
        startMediaUpload(remaining);
        return;
    }
    if (ok)
        emit toast(trKey("toastSent"));
}

void Backend::setReplyTarget(const QString &msgId, const QString &sender, const QString &text)
{
    const QString id = msgId.trimmed();
    if (id.isEmpty()) {
        return;
    }
    m_replyToId = id;
    m_replyToSender = sender.trimmed();
    QString snippet = text.trimmed();
    if (snippet.isEmpty()) {
        snippet = QString("[") + trKey("attachImage") + QString("]");
    } else if (snippet.length() > 72) {
        snippet = snippet.left(72) + "...";
    }
    m_replyToText = snippet;
    emit replyChanged();
}

void Backend::clearReplyTarget()
{
    if (m_replyToId.isEmpty() && m_replyToSender.isEmpty() && m_replyToText.isEmpty()) {
        return;
    }
    m_replyToId.clear();
    m_replyToSender.clear();
    m_replyToText.clear();
    emit replyChanged();
}

void Backend::unsendMessage(const QString &msgId)
{
    const QString id = msgId.trimmed();
    if (m_activeThreadId.isEmpty() || id.isEmpty()) {
        return;
    }
    QVariantMap body;
    body.insert("message_id", id);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/unsend", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onUnsendFinished()));
}

void Backend::deleteMessageForMe(const QString &msgId)
{
    const QString id = msgId.trimmed();
    if (m_activeThreadId.isEmpty() || id.isEmpty()) {
        return;
    }
    const QVariantMap media = m_pendingMedia.value(id);
    if (!media.isEmpty() && (media.value("thread_id").toString() != m_activeThreadId || !media.value("send_failed").toBool()))
        return;
    for (int i = m_rawMessages.size() - 1; i >= 0; --i) {
        if (m_rawMessages.at(i).value("id").toString() == id) {
            m_rawMessages.removeAt(i);
        }
    }
    m_messageIds.remove(id);
    rebuildMessagesModel();

    if (!media.isEmpty()) {
        if (media.value("kind").toString() == "voice") {
            const QString voice = media.value("upload_path").toString();
            if (!voice.isEmpty()) {
                QFile::remove(voice + ".pcm.wav");
                QFile::remove(voice);
            }
        }
        m_pendingMedia.remove(id);
        return;
    }

    QVariantMap body;
    body.insert("message_id", id);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/delete-for-me", body);
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    emit toast(trKey("toastDeletedForMe"));
}

void Backend::bulkUnsendMessages(const QStringList &messageIds)
{
    if (m_activeThreadId.isEmpty()) {
        return;
    }
    for (int i = 0; i < messageIds.size(); ++i) {
        const QString id = messageIds.at(i).trimmed();
        if (id.isEmpty()) {
            continue;
        }
        QVariantMap body;
        body.insert("message_id", id);
        QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/unsend", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::onUnsendFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() && !err.isEmpty()) {
        qWarning() << "[unsend] failed:" << err;
        emit toast(trKey("toastUnsendFailed"));
    }
}

void Backend::notifyTyping(bool hasText)
{
    if (m_activeThreadId.isEmpty() || !m_connected) {
        return;
    }
    if (hasText) {
        if (!m_typingActive) {
            m_typingActive = true;
            QVariantMap body;
            body.insert("typing", true);
            QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/typing", body);
            connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        }
        m_typingTimer->start();
    } else {
        m_typingTimer->stop();
        onTypingTimeout();
    }
}

void Backend::onTypingTimeout()
{
    if (!m_typingActive || m_activeThreadId.isEmpty()) {
        m_typingActive = false;
        return;
    }
    m_typingActive = false;
    QVariantMap body;
    body.insert("typing", false);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/typing", body);
    connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
}

void Backend::onPeerTypingTimeout()
{
    if (!m_activeThreadTypingText.isEmpty()) {
        m_activeThreadTypingText.clear();
        emit activeThreadChanged();
    }
}

void Backend::reactMessage(const QString &messageId, const QString &emoji)
{
    if (m_activeThreadId.isEmpty() || messageId.trimmed().isEmpty()) {
        return;
    }
    QVariantMap body;
    body.insert("message_id", messageId.trimmed());
    body.insert("emoji", emoji);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/react", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onReactFinished()));
}

void Backend::onReactFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() && !err.isEmpty()) {
        qWarning() << "[react] failed:" << err;
        emit toast(trKey("toastReactFailed"));
    }
}

void Backend::editMessage(const QString &messageId, const QString &text)
{
    const QString mid = messageId.trimmed();
    const QString trimmed = text.trimmed();
    if (m_activeThreadId.isEmpty() || mid.isEmpty() || trimmed.isEmpty()) {
        return;
    }
    QVariantMap body;
    body.insert("message_id", mid);
    body.insert("text", trimmed);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/edit", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onEditFinished()));
}

void Backend::onEditFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() && !err.isEmpty()) {
        qWarning() << "[edit] failed:" << err;
        emit toast(trKey("toastEditFailed"));
    }
}

void Backend::forwardMessage(const QString &messageId, const QString &targetThreadId)
{
    const QString mid = messageId.trimmed();
    const QString tid = targetThreadId.trimmed();
    if (m_activeThreadId.isEmpty() || mid.isEmpty() || tid.isEmpty()) {
        return;
    }
    QVariantMap body;
    body.insert("message_id", mid);
    body.insert("target_thread_id", tid);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/forward", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onForwardFinished()));
}

void Backend::bulkForwardMessages(const QStringList &messageIds, const QString &targetThreadId)
{
    const QString tid = targetThreadId.trimmed();
    if (m_activeThreadId.isEmpty() || tid.isEmpty()) {
        return;
    }
    int sent = 0;
    for (int i = 0; i < messageIds.size(); ++i) {
        const QString mid = messageIds.at(i).trimmed();
        if (mid.isEmpty()) {
            continue;
        }
        QVariantMap body;
        body.insert("message_id", mid);
        body.insert("target_thread_id", tid);
        QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/forward", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        ++sent;
    }
    if (sent > 0) {
        emit toast(trKey("toastForwarded"));
    }
}

void Backend::onForwardFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() && !err.isEmpty()) {
        qWarning() << "[forward] failed:" << err;
        emit toast(trKey("toastForwardFailed"));
    } else {
        emit toast(trKey("toastForwarded"));
    }
}

void Backend::searchContacts(const QString &query)
{
    if (!m_daemonReady || !m_loggedIn) {
        return;
    }
    const QString trimmed = query.trimmed();
    if (trimmed.isEmpty()) {
        m_contactSearchTimer->stop();
        m_pendingContactQuery.clear();
        executeSearchContacts(QString());
        return;
    }
    m_pendingContactQuery = trimmed;
    if (!m_contactSearching) {
        m_contactSearching = true;
        emit contactSearchingChanged();
    }
    m_contactSearchTimer->start();
}

void Backend::onContactSearchTimeout()
{
    executeSearchContacts(m_pendingContactQuery);
}

void Backend::executeSearchContacts(const QString &query)
{
    if (!m_daemonReady || !m_loggedIn) {
        if (m_contactSearching) {
            m_contactSearching = false;
            emit contactSearchingChanged();
        }
        return;
    }
    const int seq = ++m_contactSearchSeq;
    if (!m_contactSearching) {
        m_contactSearching = true;
        emit contactSearchingChanged();
    }
    const QString enc = QString::fromUtf8(QUrl::toPercentEncoding(query.trimmed()));
    QNetworkReply *reply = getRequest("/contacts?q=" + enc);
    reply->setProperty("searchSeq", seq);
    connect(reply, SIGNAL(finished()), this, SLOT(onContactsFinished()));
}

void Backend::onContactsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    if (reply->property("searchSeq").toInt() != m_contactSearchSeq) {
        return;
    }
    if (m_contactSearching) {
        m_contactSearching = false;
        emit contactSearchingChanged();
    }
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        return;
    }
    const QVariantList list = v.toMap().value("contacts").toList();
    QVariantList rows;
    QString lastSection;
    for (int i = 0; i < list.size(); ++i) {
        const QVariantMap c = list.at(i).toMap();
        const qint64 idVal = c.value("id").toLongLong();
        const QString name = c.value("name").toString().trimmed();
        if (idVal <= 0 || name.isEmpty()) {
            continue;
        }
        const QString sec = c.value("section").toString().trimmed();
        if (!sec.isEmpty() && sec != lastSection) {
            lastSection = sec;
            QVariantMap hdr;
            hdr.insert("is_header", true);
            if (sec == "suggested") {
                hdr.insert("header_title", trKey("suggestedSection"));
            } else if (sec == "more") {
                hdr.insert("header_title", trKey("morePeopleSection"));
            } else {
                hdr.insert("header_title", trKey("allContactsSection"));
            }
            rows.append(hdr);
        }
        const bool online = c.value("online").toBool();
        QString subtitle = c.value("subtitle").toString().trimmed();
        if (subtitle.isEmpty() && online) {
            subtitle = trKey("activeNow");
        }
        QVariantMap item;
        item.insert("is_header", false);
        item.insert("id", QString::number(idVal));
        item.insert("name", name);
        item.insert("avatar_url", resolveAvatarUri(toFileUri(c.value("avatar_path").toString()), m_bbmStyle));
        item.insert("initials", threadInitials(name));
        item.insert("avatar_bg", threadColorHex(idVal));
        item.insert("online", online);
        item.insert("subtitle", subtitle);
        item.insert("section", sec);
        rows.append(item);
    }
    m_contactsModel->clear();
    m_contactsModel->append(rows);
    emit contactsChanged();
}

void Backend::loadStories(bool force)
{
    if (!m_loggedIn) {
        return;
    }
    m_storiesActive = true;
    m_storyPreviewQueue.clear();
    if (m_storyPreviewReply) {
        m_storyPreviewReply->disconnect(this);
        m_storyPreviewReply->abort();
        m_storyPreviewReply->deleteLater();
        m_storyPreviewReply = 0;
    }
    if (m_storiesReply) {
        m_storiesReply->disconnect(this);
        m_storiesReply->abort();
        m_storiesReply->deleteLater();
        m_storiesReply = 0;
    }
    m_storiesLoading = true;
    m_storiesError.clear();
    emit storiesChanged();
    const QString path = force ? QString("/stories?force=1") : QString("/stories");
    m_storiesReply = getRequest(path);
    connect(m_storiesReply, SIGNAL(finished()), this, SLOT(onStoriesFinished()));
}

void Backend::resumeStoryPreviews()
{
    if (!m_loggedIn || !m_storiesModel || m_storiesModel->size() == 0) {
        return;
    }
    m_storiesActive = true;
    if (m_storyPreviewReply) {
        return;
    }
    m_storyPreviewQueue.clear();
    for (int i = 0; i < m_storiesModel->size(); ++i) {
        const QVariantMap item = m_storiesModel->value(i).toMap();
        const QString id = item.value("id").toString();
        if (!id.isEmpty() && item.value("preview_url").toString().isEmpty() && item.value("preview_text").toString().isEmpty()) {
            m_storyPreviewQueue.append(id);
        }
    }
    pumpStoryPreviewQueue();
}

void Backend::freezeStories()
{
    m_storiesActive = false;
    m_storyPreviewQueue.clear();
    bool changedTray = false;
    bool changedBucket = false;
    if (m_storyPreviewReply) {
        m_storyPreviewReply->disconnect(this);
        m_storyPreviewReply->abort();
        m_storyPreviewReply->deleteLater();
        m_storyPreviewReply = 0;
    }
    if (m_storiesReply) {
        m_storiesReply->disconnect(this);
        m_storiesReply->abort();
        m_storiesReply->deleteLater();
        m_storiesReply = 0;
    }
    if (m_storiesLoading) {
        m_storiesLoading = false;
        changedTray = true;
    }
    if (m_storyBucketReply) {
        m_storyBucketReply->disconnect(this);
        m_storyBucketReply->abort();
        m_storyBucketReply->deleteLater();
        m_storyBucketReply = 0;
    }
    if (m_storyMediaReply) {
        m_storyMediaReply->disconnect(this);
        m_storyMediaReply->abort();
        m_storyMediaReply->deleteLater();
        m_storyMediaReply = 0;
    }
    if (m_storyBucketLoading || m_storyMediaLoading) {
        m_storyBucketLoading = false;
        m_storyMediaLoading = false;
        changedBucket = true;
    }
    if (changedTray) {
        emit storiesChanged();
    }
    if (changedBucket) {
        emit activeStoryChanged();
    }
}

void Backend::pumpStoryPreviewQueue()
{
    if (!m_storiesActive || !m_loggedIn || m_storyPreviewReply || m_storyPreviewQueue.isEmpty()) {
        return;
    }
    QVariantList batch;
    while (!m_storyPreviewQueue.isEmpty() && batch.size() < 6) {
        batch.append(m_storyPreviewQueue.takeFirst());
    }
    if (batch.isEmpty()) {
        return;
    }
    QVariantMap body;
    body.insert("bucket_ids", batch);
    m_storyPreviewReply = postJson("/stories/previews", body);
    connect(m_storyPreviewReply, SIGNAL(finished()), this, SLOT(onStoryPreviewsFinished()));
}

void Backend::onStoryPreviewsFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    if (m_storyPreviewReply == reply) {
        m_storyPreviewReply = 0;
    }
    reply->deleteLater();

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (v.isValid() && v.type() == QVariant::Map && m_storiesModel) {
        const QVariantList list = v.toMap().value("previews").toList();
        for (int p = 0; p < list.size(); ++p) {
            const QVariantMap info = list.at(p).toMap();
            const QString bid = info.value("bucket_id").toString();
            if (bid.isEmpty()) {
                continue;
            }
            const QString prevUrl = toFileUri(info.value("preview_path").toString());
            const QString prevText = info.value("preview_text").toString().trimmed();
            const QString bgColor = info.value("bg_color").toString().trimmed();
            const int cardCount = info.value("card_count").toInt();
            for (int i = 0; i < m_storiesModel->size(); ++i) {
                QVariantMap row = m_storiesModel->value(i).toMap();
                if (row.value("id").toString() != bid) {
                    continue;
                }
                bool updated = false;
                if (!prevUrl.isEmpty() && row.value("preview_url").toString() != prevUrl) {
                    row.insert("preview_url", prevUrl);
                    updated = true;
                }
                if (!prevText.isEmpty() && row.value("preview_text").toString() != prevText) {
                    row.insert("preview_text", prevText);
                    updated = true;
                }
                if (!bgColor.isEmpty() && row.value("bg_color").toString() != bgColor) {
                    row.insert("bg_color", bgColor);
                    updated = true;
                }
                if (cardCount > row.value("card_count").toInt()) {
                    row.insert("card_count", cardCount);
                    updated = true;
                }
                if (updated) {
                    m_storiesModel->replace(i, row);
                }
                break;
            }
        }
    }
    if (m_storiesActive && !m_storyPreviewQueue.isEmpty()) {
        pumpStoryPreviewQueue();
    }
}

void Backend::onStoriesFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    if (m_storiesReply == reply) {
        m_storiesReply = 0;
    }
    reply->deleteLater();

    m_storiesLoading = false;
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        m_storiesError = err.isEmpty() ? QString("Failed to load stories") : err;
        emit storiesChanged();
        return;
    }
    const QVariantList list = v.toMap().value("stories").toList();
    QVariantList rows;
    for (int i = 0; i < list.size(); ++i) {
        const QVariantMap b = list.at(i).toMap();
        const QString id = b.value("id").toString().trimmed();
        if (id.isEmpty()) {
            continue;
        }
        const qint64 ownerId = b.value("owner_id").toLongLong();
        QString ownerName = b.value("owner_name").toString().trimmed();
        if (ownerName.isEmpty()) {
            ownerName = ownerId > 0 ? QString::number(ownerId) : QString("Story");
        }
        const int cardCount = b.value("card_count").toInt();
        const int unseenCount = b.value("unseen_count").toInt();
        const bool hasUnseen = b.value("has_unseen").toBool() || unseenCount > 0;
        const qint64 latestTs = b.value("latest_ts_ms").toLongLong();
        QVariantMap item;
        item.insert("id", id);
        item.insert("owner_id", ownerId > 0 ? QString::number(ownerId) : QString());
        item.insert("owner_name", ownerName);
        const QString prevUrl = toFileUri(b.value("preview_path").toString());
        const QString prevText = b.value("preview_text").toString().trimmed();
        item.insert("avatar_url", resolveAvatarUri(toFileUri(b.value("avatar_path").toString()), m_bbmStyle));
        item.insert("preview_url", prevUrl);
        item.insert("preview_text", prevText);
        item.insert("bg_color", b.value("bg_color").toString().trimmed());
        item.insert("initials", threadInitials(ownerName));
        item.insert("avatar_bg", threadColorHex(ownerId));
        item.insert("card_count", cardCount);
        item.insert("unseen_count", unseenCount);
        item.insert("has_unseen", hasUnseen);
        item.insert("is_self", b.value("is_self").toBool());
        item.insert("time_text", latestTs > 0 ? formatTimestamp(latestTs, true) : QString());
        rows.append(item);
    }
    m_storiesError.clear();
    m_storiesModel->clear();
    m_storiesModel->append(rows);
    emit storiesChanged();
    if (m_storiesActive) {
        resumeStoryPreviews();
    }
}

void Backend::openStoryBucket(const QString &bucketId, bool force)
{
    const QString id = bucketId.trimmed();
    if (!m_loggedIn || id.isEmpty()) {
        return;
    }
    if (m_storyBucketReply) {
        m_storyBucketReply->disconnect(this);
        m_storyBucketReply->abort();
        m_storyBucketReply->deleteLater();
        m_storyBucketReply = 0;
    }
    if (m_storyMediaReply) {
        m_storyMediaReply->disconnect(this);
        m_storyMediaReply->abort();
        m_storyMediaReply->deleteLater();
        m_storyMediaReply = 0;
    }
    m_storyBucketLoading = true;
    m_storyMediaLoading = false;
    m_activeStoryBucket.clear();
    m_activeStoryBucket.insert("id", id);
    m_activeStoryCards.clear();
    emit activeStoryChanged();

    QString path = "/stories/" + QString::fromUtf8(QUrl::toPercentEncoding(id));
    if (force) {
        path += "?force=1";
    }
    m_storyBucketReply = getRequest(path);
    connect(m_storyBucketReply, SIGNAL(finished()), this, SLOT(onStoryBucketFinished()));
}

void Backend::onStoryBucketFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    if (m_storyBucketReply == reply) {
        m_storyBucketReply = 0;
    }
    reply->deleteLater();

    m_storyBucketLoading = false;
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        emit activeStoryChanged();
        if (!err.isEmpty()) {
            emit toast(err);
        }
        return;
    }
    const QVariantMap map = v.toMap();
    const QVariantMap rawBucket = map.value("bucket").toMap();
    QVariantMap bucket;
    const qint64 bOwnerId = rawBucket.value("owner_id").toLongLong();
    const QString bOwnerName = rawBucket.value("owner_name").toString().trimmed();
    bucket.insert("id", rawBucket.value("id").toString());
    bucket.insert("owner_id", bOwnerId > 0 ? QString::number(bOwnerId) : QString());
    bucket.insert("owner_name", bOwnerName);
    bucket.insert("avatar_url", resolveAvatarUri(toFileUri(rawBucket.value("avatar_path").toString()), m_bbmStyle));
    bucket.insert("initials", threadInitials(bOwnerName));
    bucket.insert("avatar_bg", threadColorHex(bOwnerId));
    m_activeStoryBucket = bucket;

    const QVariantList rawCards = map.value("cards").toList();
    QVariantList cards;
    for (int i = 0; i < rawCards.size(); ++i) {
        const QVariantMap c = rawCards.at(i).toMap();
        const qint64 createdMs = c.value("created_ts_ms").toLongLong();
        const qint64 cOwnerId = c.value("owner_id").toLongLong();
        QVariantMap item;
        item.insert("id", c.value("id").toString());
        item.insert("bucket_id", c.value("bucket_id").toString());
        item.insert("owner_id", cOwnerId > 0 ? QString::number(cOwnerId) : bucket.value("owner_id").toString());
        item.insert("owner_name", c.value("owner_name").toString().isEmpty() ? bOwnerName : c.value("owner_name").toString());
        item.insert("media_type", c.value("media_type").toString());
        item.insert("image_url", toFileUri(c.value("image_path").toString()));
        item.insert("video_url", toFileUri(c.value("video_path").toString()));
        item.insert("has_video", c.value("has_video").toBool());
        item.insert("caption", c.value("caption").toString());
        item.insert("bg_color", c.value("bg_color").toString());
        item.insert("time_text", createdMs > 0 ? formatTimestamp(createdMs, true) : QString());
        item.insert("duration_ms", c.value("duration_ms").toLongLong());
        item.insert("seen", c.value("seen").toBool());
        cards.append(item);
    }
    m_activeStoryCards = cards;
    emit activeStoryChanged();
}

void Backend::fetchStoryCardMedia(const QString &bucketId, const QString &cardId)
{
    const QString bid = bucketId.trimmed();
    const QString cid = cardId.trimmed();
    if (!m_loggedIn || bid.isEmpty() || cid.isEmpty()) {
        return;
    }
    if (m_storyMediaReply) {
        m_storyMediaReply->disconnect(this);
        m_storyMediaReply->abort();
        m_storyMediaReply->deleteLater();
        m_storyMediaReply = 0;
    }
    m_storyMediaLoading = true;
    emit activeStoryChanged();

    QVariantMap body;
    body.insert("card_id", cid);
    const QString path = "/stories/" + QString::fromUtf8(QUrl::toPercentEncoding(bid)) + "/media";
    m_storyMediaReply = postJson(path, body);
    connect(m_storyMediaReply, SIGNAL(finished()), this, SLOT(onStoryMediaFinished()));
}

void Backend::onStoryMediaFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    if (m_storyMediaReply == reply) {
        m_storyMediaReply = 0;
    }
    reply->deleteLater();

    m_storyMediaLoading = false;
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        emit activeStoryChanged();
        return;
    }
    const QVariantMap c = v.toMap().value("card").toMap();
    const QString cid = c.value("id").toString();
    if (!cid.isEmpty()) {
        for (int i = 0; i < m_activeStoryCards.size(); ++i) {
            QVariantMap item = m_activeStoryCards.at(i).toMap();
            if (item.value("id").toString() == cid) {
                const QString imgUri = toFileUri(c.value("image_path").toString());
                const QString vidUri = toFileUri(c.value("video_path").toString());
                if (!imgUri.isEmpty()) {
                    item.insert("image_url", imgUri);
                }
                if (!vidUri.isEmpty()) {
                    item.insert("video_url", vidUri);
                }
                m_activeStoryCards[i] = item;
                break;
            }
        }
    }
    emit activeStoryChanged();
}

void Backend::votePoll(const QString &pollId, const QVariantList &selectedOptionIds)
{
    votePollWithAdded(pollId, selectedOptionIds, QStringList());
}

void Backend::votePollWithAdded(const QString &pollId, const QVariantList &selectedOptionIds, const QStringList &addedOptions)
{
    const QString trimmedPollId = pollId.trimmed();
    if (m_activeThreadId.isEmpty() || trimmedPollId.isEmpty()) {
        return;
    }
    QVariantList cleanIds;
    for (int i = 0; i < selectedOptionIds.size(); ++i) {
        const QString oid = selectedOptionIds.at(i).toString().trimmed();
        if (!oid.isEmpty()) {
            cleanIds.append(oid);
        }
    }
    QVariantList cleanAdded;
    for (int i = 0; i < addedOptions.size(); ++i) {
        const QString opt = addedOptions.at(i).trimmed();
        if (!opt.isEmpty()) {
            cleanAdded.append(opt);
        }
    }
    QVariantMap body;
    body.insert("poll_id", trimmedPollId);
    body.insert("selected_options", cleanIds);
    if (!cleanAdded.isEmpty()) {
        body.insert("added_options", cleanAdded);
    }
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/poll/vote", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onVotePollFinished()));
}

void Backend::onVotePollFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() && !err.isEmpty()) {
        qWarning() << "[votePoll] failed:" << err;
        emit toast(trKey("toastVoteFailed"));
    }
}

void Backend::createPoll(const QString &question, const QStringList &options)
{
    const QString q = question.trimmed();
    if (m_activeThreadId.isEmpty() || q.isEmpty()) {
        return;
    }
    QVariantList opts;
    for (int i = 0; i < options.size(); ++i) {
        const QString o = options.at(i).trimmed();
        if (!o.isEmpty()) {
            opts.append(o);
        }
    }
    if (opts.size() < 2) {
        return;
    }
    QVariantMap body;
    body.insert("question", q);
    body.insert("options", opts);
    QNetworkReply *reply = postJson("/threads/" + m_activeThreadId + "/poll", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onCreatePollFinished()));
}

void Backend::onCreatePollFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() && !err.isEmpty()) {
        qWarning() << "[createPoll] failed:" << err;
        emit toast(trKey("toastPollFailed"));
        return;
    }
    emit toast(trKey("toastPollCreated"));
}

void Backend::createGroup(const QStringList &participantIds, const QString &name)
{
    if (!m_daemonReady || !m_loggedIn) {
        return;
    }
    QVariantList ids;
    for (int i = 0; i < participantIds.size(); ++i) {
        const QString pid = participantIds.at(i).trimmed();
        if (!pid.isEmpty()) {
            ids.append(pid);
        }
    }
    if (ids.size() < 2) {
        return;
    }
    setBusy(true);
    QVariantMap body;
    body.insert("participant_ids", ids);
    if (!name.trimmed().isEmpty()) {
        body.insert("name", name.trimmed());
    }
    QNetworkReply *reply = postJson("/groups", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onCreateGroupFinished()));
}

void Backend::onCreateGroupFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    setBusy(false);

    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        if (!err.isEmpty()) {
            qWarning() << "[createGroup] failed:" << err;
        }
        emit toast(trKey("toastGroupFailed"));
        return;
    }
    const QVariantMap th = v.toMap();
    const QString tid = QString::number(th.value("id").toLongLong());
    QString name = th.value("name").toString().trimmed();
    if (name.isEmpty()) {
        name = QString("Group");
    }
    emit toast(trKey("toastGroupCreated"));
    refreshThreads();
    if (!tid.isEmpty() && tid != "0") {
        emit openThreadRequested(tid, name, false);
    }
}

void Backend::expandSystemRun(const QString &runKey)
{
    const QString key = runKey.trimmed();
    if (key.isEmpty() || m_expandedSystemRuns.contains(key)) {
        return;
    }
    m_expandedSystemRuns.insert(key);
    rebuildMessagesModel();
}

void Backend::pollEvents()
{
    if (m_shuttingDown || !m_daemonReady || m_polling) {
        return;
    }
    m_polling = true;
    QString path = QString("/events?since=%1&timeout=25").arg(m_sinceSeq);
    if (!m_eventStreamId.isEmpty())
        path += QString("&stream=") + m_eventStreamId;
    if (!m_appFullscreen || m_appAsleep || m_appLocked || !isDeviceUnlocked())
        path += QLatin1String("&consumer=background");
    m_eventsReply = getRequest(path);
    connect(m_eventsReply, SIGNAL(finished()), this, SLOT(onEventsFinished()));
}

void Backend::onEventsFinished()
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
        QTimer::singleShot(1000, this, SLOT(pollEvents()));
        return;
    }

    const bool headlessActive = isHeadlessRunning();

    QVariantMap payload = v.toMap();
    m_eventStreamId = payload.value("stream").toString();
    qulonglong seq = payload.value("seq").toULongLong();
    bool needRefreshThreads = false;
    bool needReloadActiveThread = false;
    if (seq < m_sinceSeq) {
        m_sinceSeq = seq;
        clearThreadMsgCache();
        needRefreshThreads = true;
        needReloadActiveThread = true;
    } else if (seq > m_sinceSeq) {
        m_sinceSeq = seq;
    }

    bool threadsDirty = false;
    bool messagesDirty = false;
    const QVariantMap downloadsNow = payload.value("downloads").toMap();
    const bool downloadSnapshotChanged = downloadsNow != m_downloads;
    m_downloads = downloadsNow;
    QVariantList evts = payload.value("events").toList();
    for (int i = 0; i < evts.size(); ++i) {
        QVariantMap ev = evts.at(i).toMap();
        QString type = ev.value("type").toString();
        if (type == "resync") {
            clearThreadMsgCache();
            needRefreshThreads = true;
            needReloadActiveThread = true;
        } else if (type == "status" && ev.contains("status")) {
            applyStatusMap(ev.value("status").toMap());
        } else if (type == "thread_update" && ev.contains("thread")) {
            upsertThreadMap(ev.value("thread").toMap(), true);
            threadsDirty = true;
        } else if (type == "thread_migrated") {
            const QString fromTid = QString::number(ev.value("from_thread_id").toLongLong());
            const QString toTid = QString::number(ev.value("thread_id").toLongLong());
            if (!fromTid.isEmpty() && !toTid.isEmpty() && fromTid != toTid) {
                for (int k = m_allThreads.size() - 1; k >= 0; --k) {
                    if (m_allThreads.at(k).toMap().value("id").toString() == fromTid) {
                        m_allThreads.removeAt(k);
                        threadsDirty = true;
                    }
                }
                if (m_hub) {
                    m_hub->removeThreadItem(fromTid);
                }
                invalidateThreadCache(fromTid);
                invalidateThreadCache(toTid);
                if (m_activeThreadId == fromTid) {
                    m_activeThreadId = toTid;
                    needReloadActiveThread = true;
                }
                needRefreshThreads = true;
            }
        } else if (type == "thread_deleted") {
            const QString tid = QString::number(ev.value("thread_id").toLongLong());
            if (!tid.isEmpty()) {
                for (int k = m_allThreads.size() - 1; k >= 0; --k) {
                    if (m_allThreads.at(k).toMap().value("id").toString() == tid) {
                        m_allThreads.removeAt(k);
                    }
                }
                if (m_hub) {
                    m_hub->removeThreadItem(tid);
                }
                invalidateThreadCache(tid);
                if (tid == m_activeThreadId) {
                    closeThread();
                }
                threadsDirty = true;
            }
        } else if (type == "message_deleted" && ev.contains("message")) {
            const QVariantMap msg = ev.value("message").toMap();
            const QString tid = QString::number(ev.value("thread_id").toLongLong());
            const QString mid = msg.value("id").toString();
            if (tid == m_activeThreadId && !mid.isEmpty()) {
                for (int k = m_rawMessages.size() - 1; k >= 0; --k) {
                    if (m_rawMessages.at(k).value("id").toString() == mid) {
                        m_rawMessages.removeAt(k);
                    }
                }
                m_messageIds.remove(mid);
                messagesDirty = true;
            } else if (!tid.isEmpty()) {
                invalidateThreadCache(tid);
            }
        } else if (type == "message" && ev.contains("message")) {
            QVariantMap msg = ev.value("message").toMap();
            QString tid = QString::number(msg.value("thread_id").toLongLong());
            if (tid == m_activeThreadId) {
                if (!msg.value("is_self").toBool() && !m_activeThreadTypingText.isEmpty()) {
                    m_activeThreadTypingText.clear();
                    m_peerTypingTimer->stop();
                    emit activeThreadChanged();
                }
                if (insertOrUpdateRawMessage(msg)) {
                    messagesDirty = true;
                }
                if (ev.value("notify").toBool() && m_appFullscreen && !m_appLocked && !m_appAsleep && isDeviceUnlocked() && !m_activeThreadIsRequest && !msg.value("is_self").toBool()) {
                    clearThreadNotification(tid);
                    QNetworkReply *readReply = postJson("/threads/" + tid + "/read", QVariantMap());
                    connect(readReply, SIGNAL(finished()), readReply, SLOT(deleteLater()));
                }
            } else if (!tid.isEmpty()) {
                invalidateThreadCache(tid);
            }
            const bool uiInteractive = m_appFullscreen && !m_appAsleep && isDeviceUnlocked();
            const bool viewingActive = uiInteractive && !m_appLocked && tid == m_activeThreadId;
            const bool shouldNotify = ev.value("notify").toBool() && !msg.value("is_self").toBool()
                && ((uiInteractive && !viewingActive) || (!uiInteractive && !headlessActive));
            if (shouldNotify && !m_mutedThreads.contains(tid)) {
                QVariantMap claim;
                claim.insert("thread_id", tid);
                claim.insert("message_id", msg.value("id"));
                QNetworkReply *notification = postJson(QString("/events/%1/claim-notification").arg(ev.value("seq").toULongLong()), claim);
                notification->setProperty("notification_message", msg);
                connect(notification, SIGNAL(finished()), this, SLOT(onNotificationClaimFinished()));
            }
            if (findThreadById(tid).isEmpty()) {
                needRefreshThreads = true;
            }
        } else if (type == "typing" && ev.contains("typing")) {
            QVariantMap tp = ev.value("typing").toMap();
            QString tid = QString::number(tp.value("thread_id").toLongLong());
            if (!m_activeThreadId.isEmpty() && tid == m_activeThreadId) {
                bool isTyping = tp.value("is_typing").toBool();
                if (isTyping) {
                    const QString sender = tp.value("sender_name").toString().trimmed();
                    const QString next = (!m_activeThreadCanCall && !sender.isEmpty())
                        ? (sender + " is typing...")
                        : trKey("typingNow");
                    if (m_activeThreadTypingText != next) {
                        m_activeThreadTypingText = next;
                        emit activeThreadChanged();
                    }
                    m_peerTypingTimer->start();
                } else {
                    m_peerTypingTimer->stop();
                    if (!m_activeThreadTypingText.isEmpty()) {
                        m_activeThreadTypingText.clear();
                        emit activeThreadChanged();
                    }
                }
            }
        } else if (type == "call" && ev.contains("call")) {
            QVariantMap c = ev.value("call").toMap();
            QString st = c.value("state").toString();
            if (st == "ringing" || st == "calling" || st == "ringing_out") {
                const bool isNewCall = m_callState.isEmpty();
                m_callDurationTimer->stop();
                m_callSeconds = 0;
                if (isNewCall) {
                    m_callMinimized = false;
                }
                m_callState = st;
                const QString callerNick = c.value("caller_nickname").toString().trimmed();
                m_callCallerName = (m_showNicknames && !callerNick.isEmpty()) ? callerNick : c.value("caller_name").toString();
                if (m_callCallerName.isEmpty()) {
                    m_callCallerName = c.value("caller_id").toString();
                }
                const QString evAvPath = c.value("caller_avatar_path").toString().trimmed();
                if (!evAvPath.isEmpty() && QFile::exists(evAvPath)) {
                    m_callCallerAvatarUrl = QUrl::fromLocalFile(evAvPath).toString();
                } else {
                    m_callCallerAvatarUrl = findThreadById(c.value("caller_id").toString()).value("avatar_url").toString();
                }
                if (m_callCallerAvatarUrl.isEmpty() && !m_callCallerName.isEmpty()) {
                    for (int t = 0; t < m_allThreads.size(); ++t) {
                        QVariantMap th = m_allThreads.at(t).toMap();
                        if (th.value("name").toString() == m_callCallerName && !th.value("avatar_url").toString().isEmpty()) {
                            m_callCallerAvatarUrl = th.value("avatar_url").toString();
                            break;
                        }
                    }
                }
                m_callType = c.value("call_type").toString();
                if (m_callType.isEmpty()) {
                    m_callType = "voice";
                }
                emit callChanged();
                updateCallProximity();
                updateCallScreenIdleMode();
                if (st == "ringing") {
                    m_callAudio->startTone(true);
                    if (m_appAsleep || (!m_appFullscreen && !headlessActive)) {
                        showIncomingCallDialog(m_callCallerName, m_callType);
                    }
                } else {
                    m_callAudio->startTone(false);
                }
                if (m_callType == "video" && m_callCameraEnabled && m_appFullscreen && m_callVideo && !m_callVideo->isRunning()) {
                    m_callVideo->startPreview();
                }
            } else if (st == "connected") {
                if (!m_inLockCallDialog) {
                    dismissIncomingCallDialog();
                } else {
                    const QString key = QLatin1String("incoming_call");
                    bb::platform::Notification::clearEffects(key);
                    bb::platform::Notification::deleteFromInbox(key);
                }
                bool callUpgraded = false;
                if (c.value("call_type").toString() == "video" && m_callType != "video") {
                    m_callType = "video";
                    callUpgraded = true;
                }
                const qint64 connTs = c.value("connected_at").toLongLong();
                const int syncedSec = (connTs > 0)
                    ? qMax(0, static_cast<int>((QDateTime::currentMSecsSinceEpoch() / 1000) - connTs))
                    : 0;
                if (m_callState != "connected") {
                    m_callState = "connected";
                    m_callSeconds = syncedSec;
                    m_callDurationTimer->start();
                    emit callChanged();
                    updateCallProximity();
                    updateCallScreenIdleMode();
                    if (!m_callAudio->isCallAudioRunning()) {
                        m_callAudio->startPlayback("127.0.0.1", 18080);
                    }
                    if (m_callType == "video" && !m_callVideo->isRunning()) {
                        m_callVideo->startVideo("127.0.0.1", 18080);
                    }
                    if (m_pendingCallVideo) {
                        m_pendingCallVideo = false;
                        setCallMinimized(false);
                        if (m_callType != "video") {
                            upgradeToVideoCall();
                        } else if (!m_callCameraEnabled) {
                            toggleCamera();
                        }
                    }
                } else if (m_pendingCallVideo) {
                    m_pendingCallVideo = false;
                    setCallMinimized(false);
                    if (m_callType != "video") {
                        upgradeToVideoCall();
                    } else if (!m_callCameraEnabled) {
                        toggleCamera();
                    }
                } else if (callUpgraded) {
                    if (connTs > 0 && qAbs(syncedSec - m_callSeconds) > 2) {
                        m_callSeconds = syncedSec;
                    }
                    emit callChanged();
                    updateCallProximity();
                    updateCallScreenIdleMode();
                    if (!m_callVideo->isRunning()) {
                        m_callVideo->startVideo("127.0.0.1", 18080);
                    }
                    if (m_callCameraEnabled) {
                        QVariantMap body;
                        body.insert("video_enabled", true);
                        QNetworkReply *mediaReply = postJson("/call/media", body);
                        connect(mediaReply, SIGNAL(finished()), mediaReply, SLOT(deleteLater()));
                    }
                } else if (connTs > 0 && qAbs(syncedSec - m_callSeconds) > 2) {
                    m_callSeconds = syncedSec;
                    emit callChanged();
                }
            } else if (st == "dismissed" || st == "ended") {
                dismissIncomingCallDialog();
                stopCallMedia();
                m_callDurationTimer->stop();
                m_callSeconds = 0;
                m_callMinimized = false;
                m_callMuted = false;
                m_callCameraEnabled = true;
                m_callSpeaker = false;
                m_callAudioRoute = CallAudioPlayer::RouteAuto;
                m_lastCallAudioRoute.clear();
                m_callAudio->setMuted(false);
                m_callAudio->setAudioRoute(CallAudioPlayer::RouteAuto);
                m_pendingCallVideo = false;
                QFile::remove(QDir::homePath() + "/lockcall_open_video.txt");
                m_callState.clear();
                m_callCallerName.clear();
                m_callCallerAvatarUrl.clear();
                m_callType.clear();
                updateCallProximity();
                updateCallScreenIdleMode();
                emit callChanged();
            }
        } else if (type == "update" && ev.contains("update")) {
            QVariantMap u = ev.value("update").toMap();
            QString st = u.value("state").toString();
            if (st == "downloading") {
                m_updateDownloading = true;
                m_updateProgress = u.value("percent").toInt();
                m_updateStatusText = QString("%1 %2%").arg(trKey("updateDownloading")).arg(m_updateProgress);
            } else if (st == "done") {
                m_updateDownloading = false;
                m_updateProgress = 100;
                m_updateDownloadedPath = u.value("downloaded_path").toString();
                m_updateStatusText = trKey("updateSaved") + ": " + m_updateDownloadedPath;
                emit toast(trKey("updateSaved"));
            } else if (st == "error") {
                m_updateDownloading = false;
                QString uErr = u.value("error").toString();
                if (!uErr.isEmpty()) {
                    m_updateStatusText = uErr;
                    emit toast(uErr);
                }
            }
            emit updateChanged();
        }
    }

    if (threadsDirty) {
        scheduleThreadsModelRebuild();
    }
    if (messagesDirty && !needReloadActiveThread) {
        scheduleMessagesModelRebuild();
    }
    if (downloadSnapshotChanged || (messagesDirty && !m_downloads.isEmpty())) {
        emit downloadsChanged();
    }
    if (needRefreshThreads) {
        refreshThreads();
    }
    if (needReloadActiveThread && !m_activeThreadId.isEmpty()) {
        QNetworkReply *msgReply = getRequest("/threads/" + m_activeThreadId + "/messages");
        msgReply->setProperty("chatSerial", QVariant::fromValue<qulonglong>(++m_chatRequestSerial));
        msgReply->setProperty("chatThreadId", m_activeThreadId);
        connect(msgReply, SIGNAL(finished()), this, SLOT(onMessagesFinished()));
    }

    QTimer::singleShot(0, this, SLOT(pollEvents()));
}

void Backend::upsertThreadMap(const QVariantMap &rawThread, bool deferRebuild)
{
    QVariantMap norm = normalizeThread(rawThread);
    QString id = norm.value("id").toString();
    if (id.isEmpty()) {
        return;
    }
    bool found = false;
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap existing = m_allThreads.at(i).toMap();
        if (existing.value("id").toString() == id) {
            qint64 newTs = norm.value("last_activity_ms").toLongLong();
            qint64 oldTs = existing.value("last_activity_ms").toLongLong();
            if (i > 0 && newTs > oldTs) {
                m_allThreads.removeAt(i);
                m_allThreads.insert(0, norm);
            } else {
                m_allThreads.replace(i, norm);
            }
            found = true;
            break;
        }
    }
    if (!found) {
        m_allThreads.insert(0, norm);
    }
    if (m_hub) {
        m_hub->updateThreadTitle(id, norm.value("name").toString());
    }
    if (!m_activeThreadId.isEmpty() && id == m_activeThreadId) {
        const QString newName = norm.value("name").toString();
        const QString newUrl = norm.value("avatar_url").toString();
        const QString newInit = norm.value("initials").toString();
        const QString newBg = norm.value("avatar_bg").toString();
        bool activeChanged = false;
        if (!newName.isEmpty() && newName != m_activeThreadName) {
            m_activeThreadName = newName;
            activeChanged = true;
        }
        if (newUrl != m_activeThreadAvatarUrl) {
            m_activeThreadAvatarUrl = newUrl;
            activeChanged = true;
        }
        if (!newInit.isEmpty() && newInit != m_activeThreadInitials) {
            m_activeThreadInitials = newInit;
            activeChanged = true;
        }
        if (!newBg.isEmpty() && newBg != m_activeThreadAvatarBg) {
            m_activeThreadAvatarBg = newBg;
            activeChanged = true;
        }
        const bool newOnline = norm.value("online").toBool();
        if (newOnline != m_activeThreadOnline) {
            m_activeThreadOnline = newOnline;
            activeChanged = true;
        }
        const qint64 newLastActive = norm.value("last_active_ms").toLongLong();
        if (newLastActive > 0 && newLastActive != m_activeThreadLastActiveMs) {
            m_activeThreadLastActiveMs = newLastActive;
            activeChanged = true;
        }
        const bool newIsReq = norm.value("is_request").toBool();
        if (newIsReq != m_activeThreadIsRequest) {
            m_activeThreadIsRequest = newIsReq;
            activeChanged = true;
        }
        const QString newPinId = norm.value("pinned_message_id").toString();
        const QString newPinText = norm.value("pinned_message_text").toString();
        const QString newPinSender = norm.value("pinned_message_sender").toString();
        if (newPinId != m_activeThreadPinnedId || newPinText != m_activeThreadPinnedText || newPinSender != m_activeThreadPinnedSender) {
            m_activeThreadPinnedId = newPinId;
            m_activeThreadPinnedText = newPinText;
            m_activeThreadPinnedSender = newPinSender;
            activeChanged = true;
        }
        const QString newEmoji = norm.value("custom_emoji").toString();
        const qint64 newTheme = norm.value("theme_fbid").toLongLong();
        const qint64 newDisappear = norm.value("disappearing_ttl").toLongLong();
        const QString newInvite = norm.value("invite_link").toString();
        const QString newDesc = norm.value("description").toString();
        const int newMemCnt = norm.value("member_count").toInt();
        const bool newIsComm = norm.value("is_community").toBool();
        if (newEmoji != m_activeThreadCustomEmoji || newTheme != m_activeThreadThemeFbid
            || newDisappear != m_activeThreadDisappearingTtl || newInvite != m_activeThreadInviteLink
            || newDesc != m_activeThreadDescription || newMemCnt != m_activeThreadMemberCount
            || newIsComm != m_activeThreadIsCommunity) {
            m_activeThreadCustomEmoji = newEmoji;
            m_activeThreadThemeFbid = newTheme;
            m_activeThreadDisappearingTtl = newDisappear;
            m_activeThreadInviteLink = newInvite;
            m_activeThreadDescription = newDesc;
            m_activeThreadMemberCount = newMemCnt;
            m_activeThreadIsCommunity = newIsComm;
            activeChanged = true;
        }
        const qint64 newReadWm = norm.value("read_watermark_ms").toLongLong();
        const qint64 newDelivWm = norm.value("delivered_watermark_ms").toLongLong();
        bool receiptChanged = false;
        if (newReadWm > m_activeThreadReadWatermarkMs) {
            m_activeThreadReadWatermarkMs = newReadWm;
            receiptChanged = true;
        }
        if (newDelivWm > m_activeThreadDeliveredWatermarkMs) {
            m_activeThreadDeliveredWatermarkMs = newDelivWm;
            receiptChanged = true;
        }
        if (receiptChanged) {
            rebuildMessagesModel();
        }
        if (activeChanged) {
            emit activeThreadChanged();
        }
    }
    {
        const qint64 muteExp = norm.value("mute_expire_ms").toLongLong();
        const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
        if ((muteExp == -1 || muteExp > nowMs) && !m_mutedThreads.contains(id)) {
            m_mutedThreads.insert(id);
            QSettings settings("Nhatu3rn", "Messenger10");
            settings.setValue("ui/mutedThreads", QStringList(m_mutedThreads.toList()));
            settings.sync();
            if (id == m_activeThreadId) {
                emit activeThreadChanged();
            }
        }
    }
    if (!deferRebuild) {
        scheduleThreadsModelRebuild();
    }
}

static QString formatDateHeader(const QDate &d, const QString &todayLbl, const QString &yesterdayLbl)
{
    if (!d.isValid()) {
        return QString();
    }
    QDate today = QDate::currentDate();
    if (d == today) {
        return todayLbl;
    }
    if (d == today.addDays(-1)) {
        return yesterdayLbl;
    }
    if (d.year() == today.year()) {
        return d.toString("dd/MM");
    }
    return d.toString("dd/MM/yyyy");
}

static bool isBbmStandaloneMessage(const QVariantMap &msg)
{
    const QString k = msg.value("kind").toString();
    if (!k.isEmpty() && k != "text") {
        return true;
    }
    return msg.value("is_emoji_only").toBool()
        || msg.value("is_video").toBool()
        || msg.value("is_audio").toBool()
        || msg.value("is_gif").toBool()
        || !msg.value("image_url").toString().isEmpty()
        || !msg.value("file_name").toString().isEmpty()
        || !msg.value("file_path").toString().isEmpty()
        || !msg.value("link_url").toString().isEmpty()
        || !msg.value("link_title").toString().isEmpty()
        || !msg.value("reply_to_id").toString().isEmpty()
        || !msg.value("reply_to_text").toString().isEmpty();
}

bool Backend::insertOrUpdateRawMessage(const QVariantMap &rawMsg)
{
    QVariantMap norm = normalizeMessage(rawMsg);
    QString id = norm.value("id").toString();
    QString tid = norm.value("thread_id").toString();
    if (id.isEmpty() || tid != m_activeThreadId) {
        return false;
    }
    if (m_messageIds.contains(id)) {
        for (int i = 0; i < m_rawMessages.size(); ++i) {
            QVariantMap cur = m_rawMessages.at(i);
            if (cur.value("id").toString() == id) {
                bool changed = (!norm.value("image_url").toString().isEmpty() && cur.value("image_url").toString().isEmpty())
                    || (!norm.value("link_image_url").toString().isEmpty() && cur.value("link_image_url").toString().isEmpty())
                    || (!norm.value("file_path").toString().isEmpty() && cur.value("file_path").toString().isEmpty())
                    || (norm.value("media_sending") != cur.value("media_sending"))
                    || (norm.value("send_failed") != cur.value("send_failed"))
                    || (norm.value("kind").toString() != cur.value("kind").toString())
                    || (norm.value("link_url").toString() != cur.value("link_url").toString())
                    || (norm.value("link_title").toString() != cur.value("link_title").toString())
                    || (norm.value("link_desc").toString() != cur.value("link_desc").toString())
                    || (norm.value("file_name").toString() != cur.value("file_name").toString())
                    || (norm.value("reactionsText").toString() != cur.value("reactionsText").toString())
                    || (norm.value("poll_id").toString() != cur.value("poll_id").toString())
                    || (norm.value("poll_options") != cur.value("poll_options"))
                    || (norm.value("suggestions") != cur.value("suggestions"))
                    || (norm.value("sender_name").toString() != cur.value("sender_name").toString())
                    || (norm.value("audio_duration_ms").toLongLong() != cur.value("audio_duration_ms").toLongLong())
                    || (norm.value("text").toString() != cur.value("text").toString());
                if (changed) {
                    m_rawMessages.replace(i, norm);
                }
                return changed;
            }
        }
        return false;
    }
    m_messageIds.insert(id);
    qint64 newTs = norm.value("timestamp_ms").toLongLong();
    int lo = 0;
    int hi = m_rawMessages.size();
    while (lo < hi) {
        int mid = lo + (hi - lo) / 2;
        qint64 curTs = m_rawMessages.at(mid).value("timestamp_ms").toLongLong();
        if (newTs > curTs || (newTs == curTs && id > m_rawMessages.at(mid).value("id").toString())) {
            hi = mid;
        } else {
            lo = mid + 1;
        }
    }
    m_rawMessages.insert(lo, norm);
    return true;
}

static QString escapeHtmlLite(const QString &s)
{
    QString out;
    out.reserve(s.length() + 16);
    for (int i = 0; i < s.length(); ++i) {
        const QChar c = s.at(i);
        if (c == '&') {
            out += "&amp;";
        } else if (c == '<') {
            out += "&lt;";
        } else if (c == '>') {
            out += "&gt;";
        } else if (c == '"') {
            out += "&quot;";
        } else if (c == '\n') {
            out += "<br/>";
        } else if (c != '\r') {
            out += c;
        }
    }
    return out;
}

static bool formatMentionsHtml(const QString &text, const QStringList &knownNames, const QString &accentHex, QString &outRich, QString &outOnAccent)
{
    if (!text.contains('@')) {
        return false;
    }
    const int len = text.length();
    QString rich = "<html>";
    QString onAccent = "<html>";
    bool found = false;
    int pos = 0;
    while (pos < len) {
        const int at = text.indexOf('@', pos);
        if (at < 0) {
            const QString tail = escapeHtmlLite(text.mid(pos));
            rich += tail;
            onAccent += tail;
            break;
        }
        bool validStart = (at == 0);
        if (!validStart) {
            const QChar prev = text.at(at - 1);
            validStart = (!prev.isLetterOrNumber() && prev != '_' && prev != '.');
        }
        int matchLen = 0;
        if (validStart && at + 1 < len) {
            const QString after = text.mid(at + 1);
            for (int ni = 0; ni < knownNames.size(); ++ni) {
                const QString &nm = knownNames.at(ni);
                if (after.length() >= nm.length() && after.left(nm.length()).compare(nm, Qt::CaseInsensitive) == 0) {
                    const bool boundary = (after.length() == nm.length()) || !after.at(nm.length()).isLetterOrNumber();
                    if (boundary) {
                        matchLen = 1 + nm.length();
                        break;
                    }
                }
            }
            if (matchLen == 0) {
                int end = at + 1;
                while (end < len) {
                    const QChar ch = text.at(end);
                    if (ch.isLetterOrNumber() || ch == '_' || ch == '.') {
                        ++end;
                    } else {
                        break;
                    }
                }
                while (end > at + 1 && text.at(end - 1) == '.') {
                    --end;
                }
                if (end - (at + 1) >= 2) {
                    matchLen = end - at;
                }
            }
        }
        if (matchLen > 0) {
            const QString before = escapeHtmlLite(text.mid(pos, at - pos));
            const QString span = escapeHtmlLite(text.mid(at, matchLen));
            rich += before + "<span style=\"color:" + accentHex + "\"><b>" + span + "</b></span>";
            onAccent += before + "<b><u>" + span + "</u></b>";
            found = true;
            pos = at + matchLen;
        } else {
            const QString before = escapeHtmlLite(text.mid(pos, at - pos + 1));
            rich += before;
            onAccent += before;
            pos = at + 1;
        }
    }
    if (!found) {
        return false;
    }
    outRich = rich + "</html>";
    outOnAccent = onAccent + "</html>";
    return true;
}

void Backend::rebuildMessagesModel()
{
    m_messagesRebuildTimer->stop();
    if (!m_downloads.isEmpty())
        emit downloadsChanged();
    static const int kVisibleSystemRun = 3;
    QVariantList rows;
    int n = m_rawMessages.size();
    bool receiptAssigned = false;
    const QString mentionKey = m_activeThreadId + "|" + m_activeThreadName + "|" + m_userName + "|" + QString::number(m_participantsVersion);
    if (mentionKey != m_cachedMentionKey) {
        m_cachedMentionKey = mentionKey;
        m_cachedParticipantAvatars.clear();
        m_cachedMentionNames.clear();
        m_cachedMentionNames << "everyone" << QString::fromUtf8("m\xE1\xBB\x8Di ng\xC6\xB0\xE1\xBB\x9Di") << "moi nguoi" << "all" << "here";
        if (!m_userName.trimmed().isEmpty()) {
            m_cachedMentionNames << m_userName.trimmed();
        }
        if (!m_activeThreadName.trimmed().isEmpty()) {
            m_cachedMentionNames << m_activeThreadName.trimmed();
        }
        for (int pi = 0; pi < m_activeThreadParticipants.size(); ++pi) {
            const QVariantMap pm = m_activeThreadParticipants.at(pi).toMap();
            const QString pid = pm.value("id").toString();
            const QString pAvatar = pm.value("avatar_url").toString();
            if (!pid.isEmpty() && !pAvatar.isEmpty()) {
                m_cachedParticipantAvatars.insert(pid, pAvatar);
            }
            const QString pNick = pm.value("nickname").toString().trimmed();
            const QString pName = pm.value("name").toString().trimmed();
            if (!pNick.isEmpty() && !m_cachedMentionNames.contains(pNick, Qt::CaseInsensitive)) {
                m_cachedMentionNames << pNick;
            }
            if (!pName.isEmpty() && !m_cachedMentionNames.contains(pName, Qt::CaseInsensitive)) {
                m_cachedMentionNames << pName;
            }
        }
        for (int a = 0; a < m_cachedMentionNames.size(); ++a) {
            for (int b = a + 1; b < m_cachedMentionNames.size(); ++b) {
                if (m_cachedMentionNames.at(b).length() > m_cachedMentionNames.at(a).length()) {
                    m_cachedMentionNames.swap(a, b);
                }
            }
        }
    }
    const QHash<QString, QString> &participantAvatars = m_cachedParticipantAvatars;
    const QStringList &mentionNames = m_cachedMentionNames;
    const QString mentionColor = m_lightMode ? QString("#006AE6") : QString("#60A5FA");
    QHash<QString, int> msgIndexById;
    for (int mi = 0; mi < n; ++mi) {
        const QString mid = m_rawMessages.at(mi).value("id").toString();
        if (!mid.isEmpty()) {
            msgIndexById.insert(mid, mi);
        }
    }
    const QString imgTag = QString("[") + trKey("attachImage") + QString("]");
    const QString voiceTag = QString("[") + trKey("attachVoice") + QString("]");
    const QString fileTag = QString("[") + trKey("attachFile") + QString("]");
    const QString msgTag = QString("[") + trKey("messageWord") + QString("]");
    for (int i = 0; i < n; ++i) {
        QVariantMap item = m_rawMessages.at(i);
        const QString rawSender = item.value("raw_sender_name").toString();
        if (!rawSender.isEmpty()) {
            const QString sNick = item.value("sender_nickname").toString().trimmed();
            item.insert("sender_name", (m_showNicknames && !sNick.isEmpty()) ? sNick : rawSender);
        }
        qint64 ts = item.value("timestamp_ms").toLongLong();
        QDate curDate = QDateTime::fromMSecsSinceEpoch(ts).date();
        QString sender = item.value("sender_id").toString();
        QString kind = item.value("kind").toString();

        if (kind == "system") {
            int runEnd = i;
            while (runEnd + 1 < n && m_rawMessages.at(runEnd + 1).value("kind").toString() == "system") {
                ++runEnd;
            }
            const int runLen = runEnd - i + 1;
            const QString runKey = item.value("id").toString();
            const bool collapsed = (runLen > kVisibleSystemRun && !runKey.isEmpty() && !m_expandedSystemRuns.contains(runKey));
            const int emitCount = collapsed ? kVisibleSystemRun : runLen;
            for (int k = 0; k < emitCount; ++k) {
                QVariantMap sysItem = m_rawMessages.at(i + k);
                sysItem.insert("row_type", "system");
                sysItem.insert("grouped_above", false);
                sysItem.insert("grouped_below", false);
                sysItem.insert("show_time", false);
                rows.append(sysItem);
            }
            if (collapsed) {
                QVariantMap toggleRow;
                toggleRow.insert("id", QString("sys-toggle-") + runKey);
                toggleRow.insert("row_type", "system_toggle");
                toggleRow.insert("run_key", runKey);
                toggleRow.insert("label", trKey("showAll") + " (" + QString::number(runLen - kVisibleSystemRun) + ")");
                rows.append(toggleRow);
            }
            const QDate endDate = QDateTime::fromMSecsSinceEpoch(m_rawMessages.at(runEnd).value("timestamp_ms").toLongLong()).date();
            bool needSysDateHeader = (runEnd == n - 1);
            if (!needSysDateHeader && runEnd + 1 < n) {
                qint64 olderTs = m_rawMessages.at(runEnd + 1).value("timestamp_ms").toLongLong();
                if (endDate != QDateTime::fromMSecsSinceEpoch(olderTs).date()) {
                    needSysDateHeader = true;
                }
            }
            if (needSysDateHeader && endDate.isValid()) {
                QVariantMap hdr;
                hdr.insert("row_type", "date");
                hdr.insert("date_label", formatDateHeader(endDate, trKey("today"), trKey("yesterday")));
                rows.append(hdr);
            }
            i = runEnd;
            continue;
        }

        const bool curStandalone = m_bbmStyle && isBbmStandaloneMessage(item);

        bool groupedAbove = false;
        if (!curStandalone && i + 1 < n) {
            QVariantMap older = m_rawMessages.at(i + 1);
            qint64 olderTs = older.value("timestamp_ms").toLongLong();
            QDate olderDate = QDateTime::fromMSecsSinceEpoch(olderTs).date();
            const QString olderKind = older.value("kind").toString();
            if (curDate == olderDate
                && !sender.isEmpty() && sender == older.value("sender_id").toString()
                && (ts - olderTs) <= 180000
                && kind != "call" && kind != "system" && kind != "poll"
                && olderKind != "call" && olderKind != "system" && olderKind != "poll"
                && !(m_bbmStyle && isBbmStandaloneMessage(older))) {
                groupedAbove = true;
            }
        }

        bool groupedBelow = false;
        if (!curStandalone && i - 1 >= 0) {
            QVariantMap newer = m_rawMessages.at(i - 1);
            qint64 newerTs = newer.value("timestamp_ms").toLongLong();
            QDate newerDate = QDateTime::fromMSecsSinceEpoch(newerTs).date();
            const QString newerKind = newer.value("kind").toString();
            if (curDate == newerDate
                && !sender.isEmpty() && sender == newer.value("sender_id").toString()
                && (newerTs - ts) <= 180000
                && kind != "call" && kind != "system" && kind != "poll"
                && newerKind != "call" && newerKind != "system" && newerKind != "poll"
                && !(m_bbmStyle && isBbmStandaloneMessage(newer))) {
                groupedBelow = true;
            }
        }

        if (kind == "poll") {
            groupedAbove = false;
            groupedBelow = false;
            item.insert("row_type", "poll");
            item.insert("show_time", true);
        } else {
            item.insert("row_type", "msg");
            item.insert("show_time", !groupedBelow);
            const QString rToId = item.value("reply_to_id").toString().trimmed();
            QString rText = item.value("reply_to_text").toString().trimmed();
            if (!rToId.isEmpty() || !rText.isEmpty()) {
                const QString rLower = rText.toLower();
                const bool isGeneric = rText.isEmpty()
                    || rLower == "[photo]" || rLower == "[image]"
                    || rLower == "[attachment]" || rLower == "[media]"
                    || rLower == "[message]"
                    || rLower.startsWith("replied to")
                    || rLower.startsWith(QString::fromUtf8("\xC4\x91\xC3\xA3 tr\xE1\xBA\xA3 l\xE1\xBB\x9Di"));
                if (isGeneric && !rToId.isEmpty() && msgIndexById.contains(rToId)) {
                    const QVariantMap orig = m_rawMessages.at(msgIndexById.value(rToId));
                    const QString origText = orig.value("text").toString().simplified();
                    if (!origText.isEmpty()) {
                        rText = origText.length() > 96 ? (origText.left(93).trimmed() + "...") : origText;
                    } else if (orig.value("is_gif").toBool()) {
                        rText = QString("[") + trKey("attachGif") + "]";
                    } else if (orig.value("is_video").toBool()) {
                        rText = QString("[") + trKey("attachVideo") + "]";
                    } else if (orig.value("is_audio").toBool()) {
                        rText = voiceTag;
                    } else if (!orig.value("image_url").toString().isEmpty()) {
                        rText = imgTag;
                    } else if (!orig.value("file_name").toString().isEmpty()) {
                        rText = fileTag + " " + orig.value("file_name").toString();
                    }
                }
                const QString rPostLower = rText.toLower();
                if (rPostLower == "[photo]" || rPostLower == "[image]" || rPostLower == "[attachment]" || rPostLower == "[media]") {
                    rText = imgTag;
                } else if (rPostLower == "[voice message]" || rPostLower == "[voice]" || rPostLower == "[audio]") {
                    rText = voiceTag;
                } else if (rPostLower == "[file]") {
                    rText = fileTag;
                } else if (rPostLower == "[message]") {
                    rText = msgTag;
                }
                item.insert("reply_to_text", rText);
            }
            const QString msgText = item.value("text").toString();
            QString richHtml;
            QString richOnAccent;
            if (msgText.contains('@') && formatMentionsHtml(msgText, mentionNames, mentionColor, richHtml, richOnAccent)) {
                item.insert("has_mentions", true);
                item.insert("rich_text", richHtml);
                item.insert("rich_text_on_accent", richOnAccent);
            } else {
                item.insert("has_mentions", false);
            }
            const bool isSelf = item.value("is_self").toBool();
            const bool isSendFailed = item.value("send_failed").toBool();
            QString bbmSenderName;
            if (isSelf) {
                bbmSenderName = !m_userName.isEmpty() ? m_userName : QString("Me");
            } else {
                bbmSenderName = item.value("sender_name").toString().trimmed();
                if (bbmSenderName.isEmpty()) {
                    bbmSenderName = m_activeThreadName;
                }
            }
            QString senderAvatarUrl;
            if (isSelf) {
                senderAvatarUrl = m_userAvatarUrl;
            } else {
                senderAvatarUrl = participantAvatars.value(sender);
                if (senderAvatarUrl.isEmpty() && !m_activeThreadIsGroup) {
                    senderAvatarUrl = m_activeThreadAvatarUrl;
                }
            }
            QString senderInitials = bbmSenderName.trimmed().left(1).toUpper();
            if (senderInitials.isEmpty()) {
                senderInitials = "?";
            }
            item.insert("bbm_sender_name", bbmSenderName);
            item.insert("sender_avatar_url", resolveAvatarUri(senderAvatarUrl, m_bbmStyle));
            item.insert("sender_initials", senderInitials);

            const bool sending = item.value("media_sending").toBool();
            QString bbmReceiptCode;
            if (!sending && isSelf && kind != "call" && kind != "unsent" && !isSendFailed) {
                if (ts > 0 && m_activeThreadReadWatermarkMs >= ts) {
                    bbmReceiptCode = "R";
                } else if (ts > 0 && m_activeThreadDeliveredWatermarkMs >= ts) {
                    bbmReceiptCode = "D";
                } else {
                    bbmReceiptCode = QString::fromUtf8("\xE2\x9C\x93");
                }
            }
            item.insert("bbm_receipt_code", bbmReceiptCode);

            if (sending) {
                receiptAssigned = true;
                item.insert("receipt_status", trKey("receiptSending"));
                item.insert("receipt_code", QString());
            } else if (!receiptAssigned && isSelf && kind != "call" && kind != "unsent" && !isSendFailed) {
                receiptAssigned = true;
                QString rStatus = trKey("receiptSent");
                QString rCode;
                if (ts > 0 && m_activeThreadReadWatermarkMs >= ts) {
                    rStatus = trKey("receiptSeen");
                    rCode = "R";
                    if (m_activeThreadIsGroup && !m_activeThreadParticipants.isEmpty()) {
                        QStringList seenNames;
                        for (int pi = 0; pi < m_activeThreadParticipants.size(); ++pi) {
                            const QVariantMap pm = m_activeThreadParticipants.at(pi).toMap();
                            if (!pm.value("is_self").toBool() && pm.value("read_ms").toLongLong() >= ts) {
                                QString nm = pm.value("nickname").toString().trimmed();
                                if (nm.isEmpty()) {
                                    nm = pm.value("name").toString().trimmed();
                                }
                                const int sp = nm.indexOf(' ');
                                if (sp > 0) {
                                    nm = nm.left(sp);
                                }
                                if (!nm.isEmpty()) {
                                    seenNames.append(nm);
                                }
                            }
                        }
                        if (!seenNames.isEmpty()) {
                            if (seenNames.size() > 2) {
                                rStatus += QString(" · %1, %2 +%3").arg(seenNames.at(0), seenNames.at(1)).arg(seenNames.size() - 2);
                            } else {
                                rStatus += QString(" · ") + seenNames.join(", ");
                            }
                        }
                    }
                } else if (ts > 0 && m_activeThreadDeliveredWatermarkMs >= ts) {
                    rStatus = trKey("receiptDelivered");
                    rCode = "D";
                }
                item.insert("receipt_status", rStatus);
                item.insert("receipt_code", rCode);
            } else {
                item.insert("receipt_status", QString());
                item.insert("receipt_code", QString());
            }
        }
        item.insert("grouped_above", groupedAbove);
        item.insert("grouped_below", groupedBelow);
        item.insert("timeLabel", item.value("send_failed").toBool() ? trKey("failedTapRetry") : formatTimestamp(ts, false));
        rows.append(item);

        bool needDateHeader = (i == n - 1);
        if (!needDateHeader && i + 1 < n) {
            qint64 olderTs = m_rawMessages.at(i + 1).value("timestamp_ms").toLongLong();
            if (curDate != QDateTime::fromMSecsSinceEpoch(olderTs).date()) {
                needDateHeader = true;
            }
        }
        if (needDateHeader && curDate.isValid()) {
            QVariantMap hdr;
            hdr.insert("row_type", "date");
            hdr.insert("date_label", formatDateHeader(curDate, trKey("today"), trKey("yesterday")));
            rows.append(hdr);
        }
    }
    m_lastBuiltRows = rows;
    int oldSize = m_messagesModel->size();
    int newSize = rows.size();
    QString oldFirstId = (oldSize > 0) ? m_messagesModel->value(0).toMap().value("id").toString() : QString();
    QString newFirstId = (newSize > 0) ? rows.at(0).toMap().value("id").toString() : QString();

    // Update in place when the newest row is unchanged so BottomToTop ListView keeps its scroll offset on older-message loads.
    if (oldSize > 0 && newSize > 0 && !oldFirstId.isEmpty() && oldFirstId == newFirstId) {
        int common = qMin(oldSize, newSize);
        for (int i = 0; i < common; ++i) {
            if (m_messagesModel->value(i).toMap() != rows.at(i).toMap()) {
                m_messagesModel->replace(i, rows.at(i));
            }
        }
        if (newSize > oldSize) {
            m_messagesModel->append(rows.mid(oldSize));
        } else if (newSize < oldSize) {
            for (int i = oldSize - 1; i >= newSize; --i) {
                m_messagesModel->removeAt(i);
            }
        }
        return;
    }

    // Incremental prepend fast path when new message(s) arrived at index 0.
    if (oldSize > 0 && newSize > oldSize && !oldFirstId.isEmpty()) {
        int delta = newSize - oldSize;
        if (delta <= 10 && rows.at(delta).toMap().value("id").toString() == oldFirstId) {
            for (int k = delta - 1; k >= 0; --k) {
                m_messagesModel->insert(0, rows.at(k));
            }
            int refreshEnd = qMin(newSize, delta + 3);
            for (int i = delta; i < refreshEnd; ++i) {
                if (m_messagesModel->value(i).toMap() != rows.at(i).toMap()) {
                    m_messagesModel->replace(i, rows.at(i));
                }
            }
            return;
        }
    }

    m_messagesModel->clear();
    m_messagesModel->append(rows);
}

void Backend::appendOrPrependMessage(const QVariantMap &rawMsg, bool)
{
    if (insertOrUpdateRawMessage(rawMsg)) {
        rebuildMessagesModel();
    }
}

static QString toFileUri(const QString &path)
{
    if (path.isEmpty()) {
        return QString();
    }
    if (path.startsWith("file://")) {
        return path;
    }
    return "file://" + path;
}

static QString resolveAvatarUri(const QString &fileUri, bool square)
{
    if (!square || !fileUri.startsWith("file://")) {
        return fileUri;
    }
    const QString localPath = fileUri.mid(7);
    const int slashIdx = localPath.lastIndexOf('/');
    const int dotIdx = localPath.lastIndexOf('.');
    if (dotIdx <= slashIdx) {
        return fileUri;
    }
    if (dotIdx >= 3 && localPath.mid(dotIdx - 3, 3) == QLatin1String("_sq")) {
        return fileUri;
    }
    const QString sqPath = localPath.left(dotIdx) + "_sq" + localPath.mid(dotIdx);
    if (QFile::exists(sqPath)) {
        return "file://" + sqPath;
    }
    return fileUri;
}

static QString threadInitials(const QString &name)
{
    QString s = name.trimmed();
    if (s.isEmpty()) {
        return "?";
    }
    return s.left(1).toUpper();
}

static QString threadColorHex(qint64 id)
{
    static const char *const kPalette[] = {
        "#0084FF", "#7646FF", "#00A884", "#FA3C4C", "#FF7E29", "#0099CC"
    };
    qint64 idx = (id < 0 ? -id : id) % 6;
    return QString::fromLatin1(kPalette[idx]);
}

QString Backend::localizeThreadSnippet(const QString &rawSnip) const
{
    QString snip = rawSnip;
    const QString trimmed = snip.trimmed();
    const QString lowerSnip = trimmed.toLower();
    if (lowerSnip.startsWith("[file] voice_note") || lowerSnip.startsWith("[file] audio.")) {
        return QString::fromUtf8("\xF0\x9F\x8E\xA4 ") + trKey("voiceMessage");
    }
    if (snip.startsWith(QString::fromUtf8("\xF0\x9F\x8E\xA4 Voice message"))) {
        return QString::fromUtf8("\xF0\x9F\x8E\xA4 ") + trKey("voiceMessage") + snip.mid(QString::fromUtf8("\xF0\x9F\x8E\xA4 Voice message").length());
    }
    // Keep an optional sender prefix supplied by the server.
    const int senderEnd = trimmed.indexOf(QLatin1String(": "));
    const int labelStart = trimmed.startsWith('[') ? 0 : (senderEnd >= 0 ? senderEnd + 2 : 0);
    const QString labelText = trimmed.mid(labelStart);
    static const struct { const char *label; const char *key; } labels[] = {
        {"[Photo]", "attachImage"}, {"[Image]", "attachImage"}, {"[Video]", "attachVideo"},
        {"[Link]", "previewLink"}, {"[Sticker]", "previewSticker"}, {"[GIF]", "attachGif"},
        {"[File]", "previewFile"}, {"[Location]", "attachLocation"}
    };
    for (unsigned i = 0; i < sizeof(labels) / sizeof(labels[0]); ++i) {
        const QLatin1String label(labels[i].label);
        if (labelText.compare(label, Qt::CaseInsensitive) == 0
            || labelText.startsWith(QString(label) + " ", Qt::CaseInsensitive)) {
            const int labelLength = QString(label).length();
            return trimmed.left(labelStart) + "[" + trKey(labels[i].key) + "]" + labelText.mid(labelLength);
        }
    }
    if (lowerSnip == QLatin1String("message unsent"))
        return trKey("messageUnsent");
    const QString reactedMarker = QLatin1String(" reacted ");
    const QString toYourMsgSuffix = QLatin1String(" to your message");
    if (lowerSnip.endsWith(toYourMsgSuffix)) {
        const int rIdx = lowerSnip.indexOf(reactedMarker);
        const int endIdx = trimmed.length() - toYourMsgSuffix.length();
        if (rIdx > 0 && endIdx > rIdx + reactedMarker.length()) {
            const QString actor = trimmed.left(rIdx).trimmed();
            const QString emoji = trimmed.mid(rIdx + reactedMarker.length(), endIdx - (rIdx + reactedMarker.length())).trimmed();
            if (!actor.isEmpty() && !emoji.isEmpty()) {
                return trKey("reactedToYourMsgFmt").arg(actor, emoji);
            }
        }
    }
    if (lowerSnip == QLatin1String("missed voice call") ||
        lowerSnip == QLatin1String("missed audio call") ||
        lowerSnip == QLatin1String("you missed a voice call") ||
        lowerSnip == QLatin1String("you missed an audio call") ||
        lowerSnip == QLatin1String("missed call")) {
        return trKey("missedAudioCallSnippet");
    }
    if (lowerSnip == QLatin1String("missed video call") ||
        lowerSnip == QLatin1String("you missed a video call")) {
        return trKey("missedVideoCallSnippet");
    }
    return snip;
}

static bool textHasEmojiGlyph(const QString &text)
{
    const int len = text.size();
    const QChar *d = text.constData();
    for (int i = 0; i < len; ++i) {
        const ushort u = d[i].unicode();
        if (u >= 0xD83C && u <= 0xD83E) {
            if (i + 1 < len) {
                const ushort lo = d[i + 1].unicode();
                if (lo >= 0xDC00 && lo <= 0xDFFF) {
                    return true;
                }
            }
            continue;
        }
        if ((u >= 0x2300 && u <= 0x27BF)
            || (u >= 0x2B00 && u <= 0x2BFF)
            || (u >= 0x2194 && u <= 0x2199)
            || u == 0x203C || u == 0x2049 || u == 0x20E3
            || u == 0x2122 || u == 0x2139
            || u == 0x21A9 || u == 0x21AA
            || u == 0x3030 || u == 0x303D
            || u == 0x3297 || u == 0x3299
            || u == 0xFE0F) {
            return true;
        }
    }
    return false;
}

QVariantMap Backend::normalizeThread(const QVariantMap &raw) const
{
    QVariantMap out;
    bool encrypted = raw.value("encrypted").toBool();
    QString name = raw.value("name").toString().trimmed();
    if (name.endsWith(" [E2EE]")) {
        name = name.left(name.length() - 7).trimmed();
    }
    qint64 rawId = raw.value("id").toLongLong();
    qint64 ts = raw.value("last_activity_ms").toLongLong();
    int unread = raw.value("unread_count").toInt();
    const QString peerNick = raw.value("peer_nickname").toString().trimmed();
    const QString dispName = (m_showNicknames && !peerNick.isEmpty()) ? peerNick : name;
    out.insert("id", QString::number(rawId));
    out.insert("raw_name", name);
    out.insert("peer_nickname", peerNick);
    out.insert("name", dispName);
    out.insert("initials", threadInitials(dispName));
    out.insert("avatar_bg", threadColorHex(rawId));
    {
        const QString rawSnip = raw.value("snippet").toString();
        const QString locSnip = localizeThreadSnippet(rawSnip);
        out.insert("raw_snippet", rawSnip);
        out.insert("snippet", locSnip);
        out.insert("snippet_has_emoji", textHasEmojiGlyph(locSnip));
    }
    out.insert("unread_count", unread);
    out.insert("unread_label", unread > 99 ? QString("99+") : (unread > 0 ? QString::number(unread) : QString()));
    qint64 tt = raw.value("thread_type").toLongLong();
    const qint64 parentKey = raw.value("parent_thread_key").toLongLong();
    out.insert("thread_type", tt);
    out.insert("parent_thread_key", parentKey > 0 ? QString::number(parentKey) : QString());
    out.insert("is_community_folder_raw", (tt == 6 || tt == 17));
    bool oneToOne = (tt == 0 || tt == 1 || tt == 7 || tt == 10 || tt == 13 || tt == 15);
    out.insert("encrypted", encrypted);
    out.insert("online", raw.value("online").toBool());
    out.insert("last_active_ms", raw.value("last_active_ms").toLongLong());
    out.insert("is_one_to_one", oneToOne);
    const QString folder = raw.value("folder").toString().trimmed().toLower();
    const bool isRequest = (folder == "pending" || folder == "other" || folder == "spam");
    out.insert("folder", folder);
    out.insert("is_request", isRequest);
    out.insert("mute_expire_ms", raw.value("mute_expire_ms").toLongLong());
    out.insert("pinned_message_id", raw.value("pinned_message_id").toString());
    out.insert("pinned_message_text", raw.value("pinned_message_text").toString());
    out.insert("pinned_message_sender", raw.value("pinned_message_sender").toString());
    const qint64 readWm = raw.value("read_watermark_ms").toLongLong();
    const qint64 deliveredWm = raw.value("delivered_watermark_ms").toLongLong();
    const bool lastIsSelf = raw.value("last_is_self").toBool();
    out.insert("read_watermark_ms", readWm);
    out.insert("delivered_watermark_ms", deliveredWm);
    out.insert("last_is_self", lastIsSelf);
    QString bbmReceiptCode;
    if (lastIsSelf && ts > 0) {
        if (readWm >= ts) {
            bbmReceiptCode = QString("R");
        } else if (deliveredWm >= ts) {
            bbmReceiptCode = QString("D");
        } else {
            bbmReceiptCode = QString::fromUtf8("\xE2\x9C\x93");
        }
    }
    out.insert("bbm_receipt_code", bbmReceiptCode);
    out.insert("custom_emoji", raw.value("custom_emoji").toString());
    out.insert("theme_fbid", raw.value("theme_fbid").toLongLong());
    out.insert("disappearing_ttl", raw.value("disappearing_ttl").toLongLong());
    out.insert("invite_link", raw.value("invite_link").toString());
    out.insert("description", raw.value("description").toString());
    out.insert("member_count", raw.value("member_count").toInt());
    out.insert("is_community", (tt >= 17 && tt <= 26) || (tt >= 150 && tt <= 155) || parentKey > 0);
    out.insert("avatar_url", resolveAvatarUri(toFileUri(raw.value("avatar_path").toString()), m_bbmStyle));
    out.insert("last_activity_ms", ts);
    out.insert("timeLabel", formatTimestamp(ts, true));
    return out;
}

static bool isPollAdminText(const QString &text)
{
    const QString lower = text.trimmed().toLower();
    if (lower.isEmpty() || lower.startsWith("[poll]")) {
        return false;
    }
    return lower.contains(" voted for ")
        || lower.contains(" removed their vote")
        || lower.contains(" created a poll")
        || lower.contains(" added an option")
        || lower.contains(QString::fromUtf8(" bình chọn"))
        || lower.contains(QString::fromUtf8(" bỏ phiếu"))
        || lower.contains(QString::fromUtf8(" tạo cuộc thăm dò"));
}

static QString formatReactions(const QVariantMap &reactionsMap)
{
    if (reactionsMap.isEmpty()) {
        return QString();
    }
    QStringList order;
    QMap<QString, int> counts;
    for (QVariantMap::const_iterator it = reactionsMap.constBegin(); it != reactionsMap.constEnd(); ++it) {
        QString emoji = it.value().toString();
        if (emoji.isEmpty()) {
            continue;
        }
        if (!counts.contains(emoji)) {
            order.append(emoji);
            counts.insert(emoji, 1);
        } else {
            counts[emoji] = counts[emoji] + 1;
        }
    }
    QStringList parts;
    for (int i = 0; i < order.size(); ++i) {
        QString emoji = order.at(i);
        int cnt = counts.value(emoji);
        if (cnt > 1) {
            parts.append(emoji + " " + QString::number(cnt));
        } else {
            parts.append(emoji);
        }
    }
    return parts.join("  ");
}

static qint64 probeOggOpusDurationMs(const QString &filePath, qint64 fallbackBytes)
{
    QString local = filePath.trimmed();
    if (local.startsWith("file://")) {
        local = local.mid(7);
    }
    if (!local.isEmpty()) {
        QFile f(local);
        if (f.open(QIODevice::ReadOnly)) {
            const qint64 sz = f.size();
            if (fallbackBytes <= 0 && sz > 0) {
                fallbackBytes = sz;
            }
            const qint64 tailLen = qMin<qint64>(sz, 8192);
            if (tailLen >= 27 && f.seek(sz - tailLen)) {
                const QByteArray tail = f.read(tailLen);
                const unsigned char *b = reinterpret_cast<const unsigned char *>(tail.constData());
                const int n = tail.size();
                for (int i = n - 27; i >= 0; --i) {
                    if (b[i] == 'O' && b[i + 1] == 'g' && b[i + 2] == 'g' && b[i + 3] == 'S') {
                        quint64 gran = 0;
                        for (int k = 7; k >= 0; --k) {
                            gran = (gran << 8) | static_cast<quint64>(b[i + 6 + k]);
                        }
                        if (gran > 0 && gran != Q_UINT64_C(0xFFFFFFFFFFFFFFFF)) {
                            // Opus RFC 7845 always counts granules at 48 kHz (48 samples/ms).
                            return qMax<qint64>(1000, static_cast<qint64>(gran / 48ULL));
                        }
                    }
                }
            }
        }
    }
    if (fallbackBytes > 0) {
        return qMax<qint64>(1000, (fallbackBytes * 1000) / 3400);
    }
    return 0;
}

static QString formatAudioDurationLabel(qint64 ms)
{
    if (ms <= 0) {
        return QString("0:00");
    }
    const int totalSec = qMax(1, static_cast<int>((ms + 500) / 1000));
    const int mins = totalSec / 60;
    const int secs = totalSec % 60;
    return QString("%1:%2").arg(mins).arg(secs, 2, 10, QLatin1Char('0'));
}

static QString formatFileSize(qint64 bytes)
{
    if (bytes <= 0) {
        return QString();
    }
    if (bytes < 1024) {
        return QString::number(bytes) + " B";
    }
    if (bytes < 1024 * 1024) {
        return QString::number((bytes + 512) / 1024) + " KB";
    }
    return QString::number(static_cast<double>(bytes) / (1024.0 * 1024.0), 'f', 1) + " MB";
}

static bool readImageDimensions(const QString &filePath, int *wOut, int *hOut)
{
    QString local = filePath.trimmed();
    if (local.startsWith("file://")) {
        local = local.mid(7);
    }
    if (local.isEmpty()) {
        return false;
    }
    static QHash<QString, QPair<int, int> > s_dimCache;
    const QHash<QString, QPair<int, int> >::const_iterator cached = s_dimCache.constFind(local);
    if (cached != s_dimCache.constEnd()) {
        *wOut = cached.value().first;
        *hOut = cached.value().second;
        return true;
    }
    QFile f(local);
    if (!f.open(QIODevice::ReadOnly)) {
        return false;
    }
    const QByteArray buf = f.read(65536);
    const int len = buf.size();
    const unsigned char *b = reinterpret_cast<const unsigned char *>(buf.constData());

    // PNG: 8-byte signature + IHDR width/height at offsets 16..23
    if (len >= 24 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G') {
        int w = (b[16] << 24) | (b[17] << 16) | (b[18] << 8) | b[19];
        int h = (b[20] << 24) | (b[21] << 16) | (b[22] << 8) | b[23];
        if (w > 0 && h > 0) {
            if (s_dimCache.size() >= 1024) s_dimCache.clear();
            s_dimCache.insert(local, qMakePair(w, h));
            *wOut = w;
            *hOut = h;
            return true;
        }
        return false;
    }

    // GIF: GIF87a / GIF89a little-endian uint16 at offsets 6..9
    if (len >= 10 && b[0] == 'G' && b[1] == 'I' && b[2] == 'F' && b[3] == '8') {
        int w = b[6] | (b[7] << 8);
        int h = b[8] | (b[9] << 8);
        if (w > 0 && h > 0) {
            if (s_dimCache.size() >= 1024) s_dimCache.clear();
            s_dimCache.insert(local, qMakePair(w, h));
            *wOut = w;
            *hOut = h;
            return true;
        }
        return false;
    }

    // JPEG: scan markers for EXIF Orientation (APP1) and SOF0..SOF15 frame size
    if (len >= 4 && b[0] == 0xFF && b[1] == 0xD8) {
        int pos = 2;
        bool swapWH = false;
        while (pos + 1 < len) {
            while (pos < len && b[pos] == 0xFF) {
                ++pos;
            }
            if (pos >= len) {
                break;
            }
            const unsigned char marker = b[pos++];
            if (marker == 0xD9 || marker == 0xDA) {
                break;
            }
            if (marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8)) {
                continue;
            }
            if (pos + 1 >= len) {
                break;
            }
            const int segLen = (b[pos] << 8) | b[pos + 1];
            if (segLen < 2 || pos + segLen > len) {
                break;
            }
            if (marker == 0xE1 && segLen >= 16
                && b[pos + 2] == 'E' && b[pos + 3] == 'x' && b[pos + 4] == 'i'
                && b[pos + 5] == 'f' && b[pos + 6] == 0 && b[pos + 7] == 0) {
                const int tiff = pos + 8;
                const bool little = (b[tiff] == 'I' && b[tiff + 1] == 'I');
                const bool big = (b[tiff] == 'M' && b[tiff + 1] == 'M');
                if ((little || big) && tiff + 8 <= pos + segLen) {
                    const unsigned int ifdOff = little
                        ? (b[tiff + 4] | (b[tiff + 5] << 8) | (b[tiff + 6] << 16) | (b[tiff + 7] << 24))
                        : ((b[tiff + 4] << 24) | (b[tiff + 5] << 16) | (b[tiff + 6] << 8) | b[tiff + 7]);
                    const int ifd = tiff + static_cast<int>(ifdOff);
                    if (ifd >= tiff && ifd + 2 <= pos + segLen) {
                        const int entries = little ? (b[ifd] | (b[ifd + 1] << 8)) : ((b[ifd] << 8) | b[ifd + 1]);
                        for (int i = 0; i < entries; ++i) {
                            const int e = ifd + 2 + i * 12;
                            if (e + 12 > pos + segLen) {
                                break;
                            }
                            const int tag = little ? (b[e] | (b[e + 1] << 8)) : ((b[e] << 8) | b[e + 1]);
                            if (tag == 0x0112) {
                                const int orient = little ? (b[e + 8] | (b[e + 9] << 8)) : ((b[e + 8] << 8) | b[e + 9]);
                                if (orient >= 5 && orient <= 8) {
                                    swapWH = true;
                                }
                                break;
                            }
                        }
                    }
                }
            }
            const bool isSof = (marker >= 0xC0 && marker <= 0xC3)
                || (marker >= 0xC5 && marker <= 0xC7)
                || (marker >= 0xC9 && marker <= 0xCB)
                || (marker >= 0xCD && marker <= 0xCF);
            if (isSof && segLen >= 7) {
                int h = (b[pos + 3] << 8) | b[pos + 4];
                int w = (b[pos + 5] << 8) | b[pos + 6];
                if (w > 0 && h > 0) {
                    const int rw = swapWH ? h : w;
                    const int rh = swapWH ? w : h;
                    if (s_dimCache.size() >= 1024) s_dimCache.clear();
                    s_dimCache.insert(local, qMakePair(rw, rh));
                    *wOut = rw;
                    *hOut = rh;
                    return true;
                }
                return false;
            }
            pos += segLen;
        }
    }
    return false;
}

static bool isEmojiOnlyText(const QString &raw)
{
    const QString s = raw.trimmed();
    if (s.isEmpty() || s.length() > 32) {
        return false;
    }
    int units = 0;
    for (int i = 0; i < s.length(); ++i) {
        const ushort ch = s.at(i).unicode();
        if (s.at(i).isSpace() || ch == 0x200D || ch == 0xFE0E || ch == 0xFE0F || ch == 0x20E3) {
            continue;
        }
        if (ch >= 0xD800 && ch <= 0xDBFF && i + 1 < s.length()) {
            const ushort lo = s.at(i + 1).unicode();
            if (lo >= 0xDC00 && lo <= 0xDFFF) {
                ++units;
                ++i;
                continue;
            }
            return false;
        }
        if ((ch >= 0x2300 && ch <= 0x27BF) || (ch >= 0x2B00 && ch <= 0x2BFF) ||
            ch == 0x3030 || ch == 0x303D || ch == 0x3297 || ch == 0x3299) {
            ++units;
            continue;
        }
        return false;
    }
    return units >= 1 && units <= 3;
}

QVariantMap Backend::normalizeMessage(const QVariantMap &raw) const
{
    QVariantMap out;
    qint64 ts = raw.value("timestamp_ms").toLongLong();
    qint64 fileSize = raw.value("file_size").toLongLong();
    const QString imgPath = raw.value("image_path").toString();
    int imgW = 0;
    int imgH = 0;
    if (!imgPath.isEmpty()) {
        readImageDimensions(imgPath, &imgW, &imgH);
    }
    QString textVal = raw.value("text").toString();
    QString kindVal = raw.value("kind").toString();
    if (kindVal == "unsent") {
        textVal = trKey("messageUnsent");
    }
    if (kindVal.isEmpty() && isPollAdminText(textVal)) {
        kindVal = QString("system");
    }
    QString replyVal = raw.value("reply_to_text").toString().simplified();
    if (replyVal.length() > 96) {
        replyVal = replyVal.left(93).trimmed() + QString("...");
    }
    const QString linkUrl = raw.value("link_url").toString();
    const QString linkTitle = raw.value("link_title").toString();
    const QString fileNameVal = raw.value("file_name").toString();
    const QString fileMimeVal = raw.value("file_mime").toString();
    const QString filePathVal = raw.value("file_path").toString();
    const QString lowerName = fileNameVal.toLower();
    const QString lowerPath = filePathVal.toLower();
    const bool isVideo = fileMimeVal.startsWith("video/", Qt::CaseInsensitive)
        || lowerName.endsWith(".mp4") || lowerName.endsWith(".mov")
        || lowerName.endsWith(".m4v") || lowerName.endsWith(".3gp")
        || lowerName.endsWith(".webm") || lowerName.endsWith(".mkv")
        || lowerPath.endsWith(".mp4") || lowerPath.endsWith(".mov")
        || lowerPath.endsWith(".m4v") || lowerPath.endsWith(".3gp")
        || lowerPath.endsWith(".webm") || lowerPath.endsWith(".mkv");
    const bool isGif = (kindVal == "gif")
        || imgPath.endsWith(".gif", Qt::CaseInsensitive)
        || fileMimeVal.compare("image/gif", Qt::CaseInsensitive) == 0
        || lowerName.endsWith(".gif")
        || lowerName.startsWith("gif.")
        || lowerPath.endsWith(".gif");
    const bool isAudio = !isVideo && (kindVal == "audio" || kindVal == "voice"
        || fileMimeVal.startsWith("audio/", Qt::CaseInsensitive)
        || lowerName.startsWith("voice_note") || lowerName.startsWith("voicenote")
        || lowerName.endsWith(".ogg") || lowerName.endsWith(".opus")
        || lowerName.endsWith(".m4a") || lowerName.endsWith(".mp3")
        || lowerName.endsWith(".wav") || lowerName.endsWith(".aac")
        || lowerPath.endsWith(".ogg") || lowerPath.endsWith(".opus")
        || lowerPath.endsWith(".m4a") || lowerPath.endsWith(".mp3")
        || lowerPath.endsWith(".wav") || lowerPath.endsWith(".aac"));
    qint64 audioDurMs = raw.value("audio_duration_ms").toLongLong();
    if (isAudio && audioDurMs <= 0 && (!filePathVal.isEmpty() || fileSize > 0)) {
        audioDurMs = probeOggOpusDurationMs(filePathVal, fileSize);
    }
    const bool photoOnly = !imgPath.isEmpty()
        && (!isVideo || isGif)
        && textVal.trimmed().isEmpty()
        && replyVal.isEmpty()
        && linkUrl.isEmpty()
        && linkTitle.isEmpty()
        && raw.value("suggestions").toList().isEmpty()
        && kindVal != "call"
        && kindVal != "file"
        && kindVal != "poll"
        && kindVal != "system";

    const qint64 pollIdVal = raw.value("poll_id").toLongLong();
    QVariantList pollOptions;
    QStringList pollOptLines;
    const QVariantList rawOpts = raw.value("poll_options").toList();
    int pollTotalVotes = 0;
    for (int i = 0; i < rawOpts.size(); ++i) {
        const QVariantMap opt = rawOpts.at(i).toMap();
        const qint64 optId = opt.value("id").toLongLong();
        const QString optText = opt.value("text").toString().trimmed();
        const int optVotes = opt.value("votes").toInt();
        if (optId > 0 && !optText.isEmpty() && optVotes > 0) {
            pollTotalVotes += optVotes;
        }
    }
    for (int i = 0; i < rawOpts.size(); ++i) {
        const QVariantMap opt = rawOpts.at(i).toMap();
        const qint64 optId = opt.value("id").toLongLong();
        const QString optText = opt.value("text").toString().trimmed();
        const int optVotes = opt.value("votes").toInt();
        const bool optSelected = opt.value("selected").toBool();
        if (optId <= 0 || optText.isEmpty()) {
            continue;
        }
        const int optPct = (pollTotalVotes > 0 && optVotes > 0) ? ((optVotes * 100) / pollTotalVotes) : 0;
        QVariantMap normOpt;
        normOpt.insert("id", QString::number(optId));
        normOpt.insert("text", optText);
        normOpt.insert("votes", optVotes);
        normOpt.insert("pct", optPct);
        normOpt.insert("selected", optSelected);
        pollOptions.append(normOpt);

        QString line = (optSelected ? QString::fromUtf8("✓ ") : QString::fromUtf8("• ")) + optText;
        if (optVotes > 0) {
            line += " (" + QString::number(optVotes) + ")";
        }
        pollOptLines.append(line);
    }

    out.insert("id", raw.value("id").toString());
    out.insert("thread_id", QString::number(raw.value("thread_id").toLongLong()));
    out.insert("sender_id", QString::number(raw.value("sender_id").toLongLong()));
    const QString rawSender = raw.value("sender_name").toString();
    const QString senderNick = raw.value("sender_nickname").toString().trimmed();
    out.insert("raw_sender_name", rawSender);
    out.insert("sender_nickname", senderNick);
    out.insert("sender_name", (m_showNicknames && !senderNick.isEmpty()) ? senderNick : rawSender);
    out.insert("text", textVal);
    out.insert("kind", kindVal);
    out.insert("call_type", raw.value("call_type").toString());
    out.insert("call_missed", raw.value("call_missed").toBool());
    out.insert("poll_id", pollIdVal > 0 ? QString::number(pollIdVal) : QString());
    out.insert("poll_question", raw.value("poll_question").toString());
    out.insert("poll_options", pollOptions);
    out.insert("poll_options_summary", pollOptLines.join("\n"));
    out.insert("poll_total_votes", pollTotalVotes);
    out.insert("file_name", fileNameVal);
    out.insert("file_size", fileSize);
    out.insert("file_size_label", formatFileSize(fileSize));
    out.insert("file_mime", fileMimeVal);
    out.insert("file_path", filePathVal);
    out.insert("is_video", isVideo);
    out.insert("is_gif", isGif);
    out.insert("is_audio", isAudio);
    out.insert("audio_duration_ms", audioDurMs);
    out.insert("audio_duration_label", formatAudioDurationLabel(audioDurMs));
    const QString imageUri = toFileUri(imgPath);
    out.insert("image_url", imageUri);
    QString thumbUri = imageUri;
    if (!imgPath.isEmpty() && !isGif && (imgW > 720 || imgH > 720)) {
        const int dotIdx = imgPath.lastIndexOf('.');
        const QString base = (dotIdx > 0) ? imgPath.left(dotIdx) : imgPath;
        const QString jpgThumb = base + "_thumb.jpg";
        const QString pngThumb = base + "_thumb.png";
        if (QFile::exists(jpgThumb)) {
            thumbUri = toFileUri(jpgThumb);
        } else if (QFile::exists(pngThumb)) {
            thumbUri = toFileUri(pngThumb);
        }
    }
    out.insert("thumb_url", thumbUri);
    out.insert("image_w", imgW);
    out.insert("image_h", imgH);
    out.insert("photo_only", photoOnly);
    out.insert("is_emoji_only", isEmojiOnlyText(raw.value("text").toString()));
    out.insert("link_url", linkUrl);
    out.insert("link_title", linkTitle);
    out.insert("link_desc", raw.value("link_desc").toString());
    out.insert("link_image_url", toFileUri(raw.value("link_image_path").toString()));
    out.insert("reply_to_id", raw.value("reply_to_id").toString());
    out.insert("reply_to_sender", raw.value("reply_to_sender").toString());
    out.insert("reply_to_text", replyVal);
    out.insert("suggestions", raw.value("suggestions").toList());
    const QVariantMap reactMap = raw.value("reactions").toMap();
    out.insert("reactions_map", reactMap);
    out.insert("reactionsText", formatReactions(reactMap));
    {
        QStringList distinctOrder;
        int totalReactCount = 0;
        for (QVariantMap::const_iterator it = reactMap.constBegin(); it != reactMap.constEnd(); ++it) {
            const QString em = it.value().toString().trimmed();
            if (em.isEmpty()) {
                continue;
            }
            ++totalReactCount;
            if (!distinctOrder.contains(em)) {
                distinctOrder.append(em);
            }
        }
        QStringList imgUrls;
        QStringList fallbackGlyphs;
        for (int ri = 0; ri < distinctOrder.size(); ++ri) {
            if (imgUrls.size() < 3) {
                const QString assetUrl = resolveEmojiAssetUrl(distinctOrder.at(ri));
                if (!assetUrl.isEmpty()) {
                    imgUrls.append(assetUrl);
                    continue;
                }
            }
            if (fallbackGlyphs.size() < 2) {
                fallbackGlyphs.append(distinctOrder.at(ri));
            }
        }
        out.insert("react_img_1", imgUrls.size() > 0 ? imgUrls.at(0) : QString());
        out.insert("react_img_2", imgUrls.size() > 1 ? imgUrls.at(1) : QString());
        out.insert("react_img_3", imgUrls.size() > 2 ? imgUrls.at(2) : QString());
        out.insert("react_fallback", fallbackGlyphs.join(" "));
        out.insert("react_count", totalReactCount);
    }
    const bool sendFailed = raw.value("send_failed").toBool();
    out.insert("is_self", raw.value("is_self").toBool());
    out.insert("media_sending", raw.value("media_sending").toBool());
    out.insert("send_failed", sendFailed);
    out.insert("timestamp_ms", ts);
    out.insert("timeLabel", sendFailed ? trKey("failedTapRetry") : formatTimestamp(ts, false));
    return out;
}

void Backend::openUrl(const QString &url)
{
    QString trimmed = url.trimmed();
    if (trimmed.isEmpty()) {
        return;
    }
    QUrl target = QUrl::fromUserInput(trimmed);
    if (!target.isValid() || (target.scheme() != "http" && target.scheme() != "https")) {
        emit toast(trKey("toastInvalidLink"));
        return;
    }
    QSettings settings;
    const QString savedTarget = settings.value("ui/defaultUrlTarget").toString().trimmed();
    const QString host = target.host().toLower();
    const bool isYouTube = (host == "youtube.com" || host.endsWith(".youtube.com")) || host == "youtu.be" || host.endsWith(".youtu.be");
    if (savedTarget.isEmpty() || (savedTarget.contains("bbtube", Qt::CaseInsensitive) && !isYouTube)) {
        openUrlIn(target.toString());
        return;
    }
    bb::system::InvokeRequest req;
    req.setTarget(savedTarget);
    req.setAction("bb.action.OPEN");
    req.setUri(target);
    qDebug() << "[OpenUrl] invoking default target:" << savedTarget << target.toString();
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::openUrlIn(const QString &url)
{
    QString trimmed = url.trimmed();
    if (trimmed.isEmpty()) {
        return;
    }
    QUrl target = QUrl::fromUserInput(trimmed);
    if (!target.isValid() || (target.scheme() != "http" && target.scheme() != "https")) {
        emit toast(trKey("toastInvalidLink"));
        return;
    }
    m_pendingOpenUrl = target;
    m_pendingOpenTargets.clear();
    bb::system::InvokeQueryTargetsRequest qreq;
    qreq.setAction("bb.action.OPEN");
    qreq.setUri(target);
    qreq.setTargetTypes(bb::system::InvokeTarget::Application | bb::system::InvokeTarget::Card);
    bb::system::InvokeQueryTargetsReply *reply = m_invoke->queryTargets(qreq);
    if (!reply) {
        bb::system::InvokeRequest req;
        req.setTarget("sys.browser");
        req.setAction("bb.action.OPEN");
        req.setUri(target);
        bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
        if (reply) {
            connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        }
        return;
    }
    connect(reply, SIGNAL(finished()), this, SLOT(onOpenUrlQueryFinished()));
}

void Backend::onOpenUrlQueryFinished()
{
    bb::system::InvokeQueryTargetsReply *reply = qobject_cast<bb::system::InvokeQueryTargetsReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    if (!m_pendingOpenUrl.isValid()) {
        return;
    }
    QStringList targetIds;
    QStringList targetLabels;
    QSet<QString> seen;
    const QList<bb::system::InvokeAction> actions = reply->actions();
    for (int i = 0; i < actions.size(); ++i) {
        const QList<bb::system::InvokeTarget> targets = actions.at(i).targets();
        for (int j = 0; j < targets.size(); ++j) {
            const bb::system::InvokeTarget &t = targets.at(j);
            const QString id = t.name().trimmed();
            if (id.isEmpty() || seen.contains(id) || id.startsWith("com.NhatLee.MessengerX")) {
                continue;
            }
            seen.insert(id);
            QString label = t.label().trimmed();
            if (label.isEmpty()) {
                label = id;
            }
            targetIds.append(id);
            targetLabels.append(label);
        }
    }
    if (targetIds.isEmpty()) {
        bb::system::InvokeRequest req;
        req.setTarget("sys.browser");
        req.setAction("bb.action.OPEN");
        req.setUri(m_pendingOpenUrl);
        qDebug() << "[OpenUrl] queryTargets empty -> fallback sys.browser:" << m_pendingOpenUrl.toString();
        bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
        if (reply) {
            connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
        }
        return;
    }
    m_pendingOpenTargets = targetIds;
    QSettings settings;
    const QString savedTarget = settings.value("ui/defaultUrlTarget").toString().trimmed();
    bb::system::SystemListDialog *dlg = new bb::system::SystemListDialog(trKey("openAlways"), trKey("cancel"), this);
    dlg->setTitle(trKey("openInTitle"));
    dlg->customButton()->setLabel(trKey("openOnce"));
    int selectedIdx = 0;
    for (int i = 0; i < targetIds.size(); ++i) {
        if (!savedTarget.isEmpty() && targetIds.at(i) == savedTarget) {
            selectedIdx = i;
            break;
        }
    }
    for (int i = 0; i < targetLabels.size(); ++i) {
        dlg->appendItem(targetLabels.at(i), true, i == selectedIdx);
    }
    connect(dlg, SIGNAL(finished(bb::system::SystemUiResult::Type)),
            this, SLOT(onOpenUrlDialogFinished(bb::system::SystemUiResult::Type)));
    dlg->show();
}

void Backend::onOpenUrlDialogFinished(bb::system::SystemUiResult::Type result)
{
    bb::system::SystemListDialog *dlg = qobject_cast<bb::system::SystemListDialog *>(sender());
    if (!dlg) {
        return;
    }
    const QList<int> sel = dlg->selectedIndices();
    dlg->deleteLater();
    if (result != bb::system::SystemUiResult::ConfirmButtonSelection &&
        result != bb::system::SystemUiResult::CustomButtonSelection) {
        return;
    }
    int idx = sel.isEmpty() ? 0 : sel.first();
    if (idx < 0 || idx >= m_pendingOpenTargets.size() || !m_pendingOpenUrl.isValid()) {
        return;
    }
    const QString chosen = m_pendingOpenTargets.at(idx);
    if (result == bb::system::SystemUiResult::ConfirmButtonSelection) {
        QSettings settings;
        settings.setValue("ui/defaultUrlTarget", chosen);
        settings.sync();
    }
    bb::system::InvokeRequest req;
    req.setTarget(chosen);
    req.setAction("bb.action.OPEN");
    req.setUri(m_pendingOpenUrl);
    qDebug() << "[OpenUrl] invoking chosen target:" << chosen << m_pendingOpenUrl.toString();
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::openFile(const QString &path, const QString &fileName, const QString &mimeType)
{
    QString localPath = path.trimmed();
    if (localPath.startsWith("file://")) {
        localPath = localPath.mid(7);
    }
    if (localPath.isEmpty()) {
        emit toast(trKey("toastFileNotDownloaded"));
        return;
    }
    QFileInfo srcInfo(localPath);
    if (!srcInfo.exists() || !srcInfo.isFile()) {
        emit toast(trKey("toastFileNotFound"));
        return;
    }

    QByteArray header;
    {
        QFile f(localPath);
        if (f.open(QIODevice::ReadOnly)) {
            header = f.read(16);
            f.close();
        }
    }

    QString cleanMime = mimeType.section(';', 0, 0).trimmed().toLower();
    if (cleanMime.isEmpty() && header.size() >= 8 && header.mid(4, 4) == "ftyp") {
        cleanMime = "video/mp4";
    }

    QString safeName = QFileInfo(fileName.trimmed()).fileName();
    for (int i = 0; i < safeName.size(); ++i) {
        const QChar c = safeName.at(i);
        if (c == ':' || c == '*' || c == '?' || c == '"' || c == '<' || c == '>' || c == '|') {
            safeName[i] = '_';
        }
    }
    if (safeName.isEmpty() || safeName == "." || safeName == "..") {
        safeName = srcInfo.fileName();
    }

    QString inferredExt;
    if (cleanMime == "video/mp4") inferredExt = "mp4";
    else if (cleanMime == "video/quicktime") inferredExt = "mov";
    else if (cleanMime == "video/webm") inferredExt = "webm";
    else if (cleanMime == "video/3gpp") inferredExt = "3gp";
    else if (cleanMime == "audio/mp4" || cleanMime == "audio/x-m4a" || cleanMime == "audio/m4a") inferredExt = "m4a";
    else if (cleanMime == "audio/mpeg") inferredExt = "mp3";
    else if (cleanMime == "audio/ogg" || cleanMime == "application/ogg") inferredExt = "ogg";
    else if (cleanMime == "application/pdf") inferredExt = "pdf";

    QString curSuffix = QFileInfo(safeName).suffix().trimmed().toLower();
    if (curSuffix.isEmpty() || curSuffix == "bin") {
        QString useExt = !inferredExt.isEmpty() ? inferredExt : srcInfo.suffix().trimmed().toLower();
        if (!useExt.isEmpty() && useExt != "bin") {
            if (curSuffix == "bin" && safeName.endsWith(".bin", Qt::CaseInsensitive)) {
                safeName = safeName.left(safeName.length() - 4);
            }
            safeName += "." + useExt;
        }
    }

    QString invokePath = localPath;
    QString sharedDir = "/accounts/1000/shared/downloads/MessengerX";
    if (QDir().mkpath(sharedDir)) {
        ::chmod(sharedDir.toUtf8().constData(), 0755);
        QString destPath = sharedDir + "/" + safeName;
        QFileInfo destInfo(destPath);
        if (!destInfo.exists() || destInfo.size() != srcInfo.size()) {
            QFile::remove(destPath);
            if (QFile::copy(localPath, destPath)) {
                invokePath = destPath;
            }
        } else {
            invokePath = destPath;
        }
        if (invokePath == destPath) {
            ::chmod(destPath.toUtf8().constData(), 0644);
            QFile::setPermissions(destPath, QFile::ReadOwner | QFile::WriteOwner | QFile::ReadGroup | QFile::ReadOther);
        }
    }

    qWarning() << "[openFile] size=" << srcInfo.size()
               << "mime=" << cleanMime
               << "path=" << invokePath
               << "hdr=" << QString::fromLatin1(header.left(12).toHex());

    bb::system::InvokeRequest req;
    req.setAction(cleanMime.startsWith("video/") ? "bb.action.VIEW" : "bb.action.OPEN");
    if (!cleanMime.isEmpty()) {
        req.setMimeType(cleanMime);
    }
    req.setUri(QUrl::fromLocalFile(invokePath));
    if (invokePath == localPath) {
        req.setFileTransferMode(bb::system::FileTransferMode::CopyReadOnly);
    }
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::saveImage(const QString &path)
{
    QString localPath = path.trimmed();
    if (localPath.startsWith("file://")) {
        localPath = localPath.mid(7);
    }
    if (localPath.isEmpty()) {
        emit toast(trKey("toastFileNotDownloaded"));
        return;
    }
    QFileInfo srcInfo(localPath);
    if (!srcInfo.exists() || !srcInfo.isFile()) {
        emit toast(trKey("toastFileNotFound"));
        return;
    }

    QString targetDir = "/accounts/1000/shared/photos/MessengerX";
    if (!QDir().mkpath(targetDir)) {
        targetDir = "/accounts/1000/shared/downloads/MessengerX";
        if (!QDir().mkpath(targetDir)) {
            emit toast(trKey("toastPhotoSaveFailed"));
            return;
        }
    }
    ::chmod(targetDir.toUtf8().constData(), 0755);

    QString ext = srcInfo.suffix().trimmed().toLower();
    if (ext.isEmpty()) {
        ext = "jpg";
    }
    QString stamp = QDateTime::currentDateTime().toString("yyyyMMdd_HHmmss");
    QString baseName = "MessengerX_" + stamp;
    QString destPath = targetDir + "/" + baseName + "." + ext;
    int idx = 1;
    while (QFile::exists(destPath)) {
        destPath = targetDir + "/" + baseName + "_" + QString::number(idx++) + "." + ext;
    }

    if (!QFile::copy(localPath, destPath)) {
        emit toast(trKey("toastPhotoSaveFailed"));
        return;
    }
    ::chmod(destPath.toUtf8().constData(), 0644);
    emit toast(trKey("toastPhotoSaved"));
}

void Backend::copyText(const QString &text)
{
    if (text.isEmpty()) {
        return;
    }
    bb::system::Clipboard clipboard;
    clipboard.clear();
    clipboard.insert("text/plain", text.toUtf8());
    emit toast(trKey("toastCopied"));
}

static QString mimeTypeForImagePath(const QString &path)
{
    const QString lower = path.toLower();
    if (lower.endsWith(".png")) return QLatin1String("image/png");
    if (lower.endsWith(".gif")) return QLatin1String("image/gif");
    if (lower.endsWith(".webp")) return QLatin1String("image/webp");
    if (lower.endsWith(".bmp")) return QLatin1String("image/bmp");
    return QLatin1String("image/jpeg");
}

static QString mirrorToSharedPreview(const QString &pathOrUri)
{
    QString localPath = pathOrUri.trimmed();
    if (localPath.startsWith("file://")) {
        localPath = localPath.mid(7);
    }
    if (localPath.isEmpty()) {
        return QString();
    }
    QFileInfo srcInfo(localPath);
    if (!srcInfo.exists() || !srcInfo.isFile()) {
        return QString();
    }
    if (localPath.startsWith("/accounts/1000/shared/")) {
        return localPath;
    }
    const QString dirPath = QLatin1String("/accounts/1000/shared/downloads/MessengerX/.preview");
    if (!QDir().mkpath(dirPath)) {
        return QString();
    }
    ::chmod(dirPath.toUtf8().constData(), 0755);
    const QString dstPath = dirPath + "/" + srcInfo.fileName();
    if (QFile::exists(dstPath)) {
        QFile::remove(dstPath);
    }
    if (!QFile::copy(localPath, dstPath)) {
        return QString();
    }
    ::chmod(dstPath.toUtf8().constData(), 0644);
    return dstPath;
}

bool Backend::copyImageToClipboard(const QString &path)
{
    QString localPath = path.trimmed();
    if (localPath.startsWith("file://")) {
        localPath = localPath.mid(7);
    }
    QFile file(localPath);
    if (localPath.isEmpty() || !file.exists() || !file.open(QIODevice::ReadOnly)) {
        emit toast(trKey("toastFileNotFound"));
        return false;
    }
    const QByteArray bytes = file.readAll();
    file.close();
    if (bytes.isEmpty()) {
        return false;
    }
    bb::system::Clipboard clipboard;
    clipboard.clear();
    clipboard.insert(mimeTypeForImagePath(localPath), bytes);
    emit toast(trKey("toastCopied"));
    return true;
}

void Backend::openInPicturesCard(const QString &path)
{
    const QString sharedPath = mirrorToSharedPreview(path);
    if (sharedPath.isEmpty()) {
        emit toast(trKey("toastFileNotFound"));
        return;
    }
    bb::system::InvokeRequest req;
    req.setTarget("sys.pictures.card.previewer");
    req.setAction("bb.action.VIEW");
    req.setMimeType(mimeTypeForImagePath(sharedPath));
    req.setUri(QUrl::fromLocalFile(sharedPath));
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::shareImageExternal(const QString &path)
{
    const QString sharedPath = mirrorToSharedPreview(path);
    if (sharedPath.isEmpty()) {
        emit toast(trKey("toastFileNotFound"));
        return;
    }
    bb::system::InvokeRequest req;
    req.setAction("bb.action.SHARE");
    req.setMimeType(mimeTypeForImagePath(sharedPath));
    req.setUri(QUrl::fromLocalFile(sharedPath));
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::shareTextExternal(const QString &text)
{
    if (text.trimmed().isEmpty()) {
        return;
    }
    bb::system::InvokeRequest req;
    req.setAction("bb.action.SHARE");
    req.setMimeType("text/plain");
    req.setData(text.toUtf8());
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
}

void Backend::exportCombinedLogs()
{
    const QString destDir = QLatin1String("/accounts/1000/shared/documents");
    QDir().mkpath(destDir);
    const QString stamp = QDateTime::currentDateTime().toString("yyyyMMdd_HHmmss");
    const QString fileName = "MessengerX_export_" + stamp + ".log";
    const QString destPath = destDir + "/" + fileName;

    QFile out(destPath);
    if (!out.open(QIODevice::WriteOnly | QIODevice::Truncate | QIODevice::Text)) {
        emit toast(trKey("toastSaveFailed"));
        return;
    }
    struct LogSrc {
        QString path;
        const char *header;
        qint64 tailBytes;
    };
    const QString home = QDir::homePath();
    const LogSrc sources[] = {
        { QLatin1String("/accounts/1000/shared/documents/MessengerX.log"), "\n===== SHARED UI/HL LOG (last 128 KB) =====\n", 131072 },
        { home + "/headless.log", "\n===== HEADLESS LOG (last 128 KB) =====\n", 131072 },
        { home + "/messenger-daemon.log", "\n===== GO DAEMON LOG (last 256 KB) =====\n", 262144 }
    };
    int written = 0;
    for (unsigned i = 0; i < sizeof(sources) / sizeof(sources[0]); ++i) {
        QFile in(sources[i].path);
        if (!in.exists() || in.size() <= 0 || !in.open(QIODevice::ReadOnly)) {
            continue;
        }
        out.write(sources[i].header);
        if (sources[i].tailBytes > 0 && in.size() > sources[i].tailBytes) {
            in.seek(in.size() - sources[i].tailBytes);
            in.readLine(); // discard partial log line; it may start inside a secret value
            out.write("...[truncated older lines]...\n");
        }
        while (!in.atEnd()) {
            const QByteArray chunk = in.readLine(65536);
            if (!chunk.endsWith('\n') && !in.atEnd()) {
                // Do not export partial oversized lines; sanitizers need whole fields.
                while (!in.atEnd() && !in.readLine(65536).endsWith('\n')) {}
                out.write("[oversized log line omitted]\n");
                continue;
            }
            if (!chunk.isEmpty()) {
                QString line = QString::fromUtf8(chunk);
                // Legacy Go diagnostics may contain complete CTA URLs or titles.
                line.replace(QRegExp("\"(xma_title|title|cta_action|cta_native|action_url)\"\\s*:\\s*\"(?:[^\"\\\\]|\\\\.)*\""), "\"\\1\":\"***\"");
                out.write(LogSanitizer::sanitize(line).toUtf8());
            }
        }
        out.write("\n");
        in.close();
        written++;
    }
    out.flush();
    out.close();
    if (written == 0) {
        QFile::remove(destPath);
        emit toast(trKey("toastFileNotFound"));
        return;
    }
    ::chmod(destPath.toUtf8().constData(), 0644);
    emit toast(fileName);
}

static QString notifKeyForThread(const QString &threadId)
{
    QString key = "msg_";
    for (int i = 0; i < threadId.length(); ++i) {
        QChar ch = threadId.at(i);
        if (ch.isLetterOrNumber() || ch == QLatin1Char('_')) {
            key.append(ch);
        } else {
            key.append(QLatin1Char('_'));
        }
    }
    return key;
}

QVariantMap Backend::findThreadById(const QString &threadId) const
{
    for (int i = 0; i < m_allThreads.size(); ++i) {
        QVariantMap t = m_allThreads.at(i).toMap();
        if (t.value("id").toString() == threadId) {
            return t;
        }
    }
    return QVariantMap();
}

void Backend::onNotificationClaimFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply)
        return;
    reply->deleteLater();
    if (m_shuttingDown || !parseJsonReply(reply, 0).toMap().value("claimed").toBool())
        return;
    const QVariantMap msg = reply->property("notification_message").toMap();
    const QString tid = QString::number(msg.value("thread_id").toLongLong());
    if (!(m_appFullscreen && !m_appLocked && !m_appAsleep && isDeviceUnlocked() && tid == m_activeThreadId))
        postMessageNotification(tid, msg);
}

void Backend::postMessageNotification(const QString &threadId, const QVariantMap &msg)
{
    if (threadId.isEmpty() || m_mutedThreads.contains(threadId)) {
        return;
    }
    if (m_appFullscreen && !m_appLocked && !m_appAsleep && isDeviceUnlocked() && threadId == m_activeThreadId) {
        return;
    }
    QVariantMap thread = findThreadById(threadId);
    QString title = thread.value("name").toString().trimmed();
    QString sender = msg.value("sender_name").toString().trimmed();
    if (HubIntegration::isPlaceholderTitle(title)) {
        title.clear();
    }
    if (HubIntegration::isPlaceholderTitle(sender)) {
        sender.clear();
    }
    if (title.isEmpty()) {
        title = sender.isEmpty() ? QString("MessengerX") : sender;
    } else if (!thread.value("is_one_to_one", true).toBool() && !sender.isEmpty()) {
        title = sender + " in " + title;
    }

    const QString body = HubIntegration::formatNotificationBody(msg);

    const qint64 ts = msg.value("timestamp_ms").toLongLong();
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
}

void Backend::openMessagePopup()
{
    const QString tid = m_messagePopupThreadId;
    QString title = m_messagePopupTitle;
    dismissMessagePopup();
    if (tid.isEmpty()) {
        return;
    }
    const QVariantMap th = findThreadById(tid);
    const bool enc = th.value("encrypted").toBool();
    const QString tname = th.value("name").toString().trimmed();
    if (!tname.isEmpty()) {
        title = tname;
    }
    emit openThreadRequested(tid, title, enc);
}

void Backend::dismissMessagePopup()
{
    m_messagePopupTimer->stop();
    if (!m_messagePopupVisible && m_messagePopupThreadId.isEmpty()) {
        return;
    }
    m_messagePopupVisible = false;
    m_messagePopupThreadId.clear();
    m_messagePopupTitle.clear();
    m_messagePopupBody.clear();
    emit messagePopupChanged();
}

void Backend::onMessagePopupTimeout()
{
    dismissMessagePopup();
}

void Backend::pauseMessagePopupTimer()
{
    m_messagePopupTimer->stop();
}

void Backend::sendQuickReply(const QString &threadId, const QString &text)
{
    const QString tid = threadId.trimmed();
    const QString trimmed = text.trimmed();
    if (tid.isEmpty() || trimmed.isEmpty() || !m_loggedIn) {
        return;
    }
    QVariantMap body;
    body.insert("text", trimmed);
    QNetworkReply *reply = postJson("/threads/" + tid + "/send", body);
    connect(reply, SIGNAL(finished()), this, SLOT(onQuickReplyFinished()));
    dismissMessagePopup();
}

void Backend::onQuickReplyFinished()
{
    QNetworkReply *reply = qobject_cast<QNetworkReply *>(sender());
    if (!reply) {
        return;
    }
    reply->deleteLater();
    QString err;
    QVariant v = parseJsonReply(reply, &err);
    if (!v.isValid() || v.type() != QVariant::Map) {
        emit toast(trKey("toastSendFailed"));
        return;
    }
    emit toast(trKey("receiptSent"));
}

void Backend::clearThreadNotification(const QString &threadId)
{
    if (threadId.isEmpty()) {
        return;
    }
    if (m_hub) {
        m_hub->markThreadRead(threadId);
    }
    const QString key = notifKeyForThread(threadId);
    bb::platform::Notification::clearEffects(key);
    bb::platform::Notification::deleteFromInbox(key);
}

void Backend::acquireUiForegroundLock()
{
    if (m_uiFgLockFd >= 0) {
        return;
    }
    const QByteArray path = (QDir::homePath() + "/ui_fg.lock").toLocal8Bit();
    int fd = ::open(path.constData(), O_RDWR | O_CREAT, 0600);
    if (fd < 0) {
        return;
    }
    ::fcntl(fd, F_SETFD, FD_CLOEXEC);
    struct flock fl;
    std::memset(&fl, 0, sizeof(fl));
    fl.l_type = F_WRLCK;
    fl.l_whence = SEEK_SET;
    fl.l_start = 0;
    fl.l_len = 0;
    if (::fcntl(fd, F_SETLK, &fl) == -1) {
        ::close(fd);
        return;
    }
    m_uiFgLockFd = fd;
}

void Backend::releaseUiForegroundLock()
{
    if (m_uiFgLockFd >= 0) {
        ::close(m_uiFgLockFd);
        m_uiFgLockFd = -1;
    }
}

void Backend::acquireUiAliveLock()
{
    if (m_uiAliveLockFd >= 0) {
        return;
    }
    const QByteArray path = (QDir::homePath() + "/ui_alive.lock").toLocal8Bit();
    int fd = ::open(path.constData(), O_RDWR | O_CREAT, 0600);
    if (fd < 0) {
        return;
    }
    ::fcntl(fd, F_SETFD, FD_CLOEXEC);
    struct flock fl;
    std::memset(&fl, 0, sizeof(fl));
    fl.l_type = F_WRLCK;
    fl.l_whence = SEEK_SET;
    fl.l_start = 0;
    fl.l_len = 0;
    if (::fcntl(fd, F_SETLK, &fl) == -1) {
        ::close(fd);
        return;
    }
    m_uiAliveLockFd = fd;
}

void Backend::releaseUiAliveLock()
{
    if (m_uiAliveLockFd >= 0) {
        ::close(m_uiAliveLockFd);
        m_uiAliveLockFd = -1;
    }
}

bool Backend::isHeadlessRunning() const
{
    const QByteArray path = (QDir::homePath() + "/headless.lock").toLocal8Bit();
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

void Backend::invokeHeadlessStart()
{
    if (isHeadlessRunning()) {
        return;
    }
    if (m_daemon && m_daemon->state() != QProcess::NotRunning) {
        return;
    }
    bb::system::InvokeRequest req;
    req.setTarget("com.NhatLee.MessengerX.service");
    req.setAction("com.NhatLee.MessengerX.service.START");
    req.setMimeType("*");
    req.setUri(QUrl("data://local"));
    bb::system::InvokeTargetReply *reply = m_invoke->invoke(req);
    if (reply) {
        connect(reply, SIGNAL(finished()), this, SLOT(onHeadlessInvokeFinished()));
    }
}

void Backend::onHeadlessInvokeFinished()
{
    bb::system::InvokeTargetReply *reply = qobject_cast<bb::system::InvokeTargetReply *>(sender());
    if (!reply) {
        return;
    }
    if (reply->error() != bb::system::InvokeReplyError::None) {
        qWarning() << "[Headless] invoke error=" << reply->error();
    } else {
        qDebug() << "[Headless] invoke START succeeded";
    }
    reply->deleteLater();
}

void Backend::onAppFullscreen()
{
    m_appFullscreen = true;
    if (m_appLockEnabled && !m_appLocked && m_backgroundedAtMs > 0) {
        const qint64 elapsedMs = QDateTime::currentMSecsSinceEpoch() - m_backgroundedAtMs;
        if (elapsedMs >= static_cast<qint64>(m_appLockAutoSeconds) * 1000LL) {
            m_appLocked = true;
            emit appLockChanged();
        }
    }
    m_backgroundedAtMs = 0;
    acquireUiForegroundLock();
    dismissIncomingCallDialog();
    if (!m_daemonReady && !isHeadlessRunning()) {
        invokeHeadlessStart();
    }
    if (m_daemonReady && m_loggedIn && !m_connected && m_lastError.isEmpty()) {
        QVariantMap body;
        body["soft"] = true;
        QNetworkReply *reply = postJson("/reconnect", body);
        connect(reply, SIGNAL(finished()), reply, SLOT(deleteLater()));
    }
    if (m_callState == "ringing" && m_callAudio) {
        m_callAudio->startTone(true);
    }
    updateCallProximity();
    updateCallScreenIdleMode();
    if (m_callVideo) {
        m_callVideo->setDisplayActive(true);
    }
    {
        const QString vfPath = QDir::homePath() + "/lockcall_open_video.txt";
        if (QFile::exists(vfPath)) {
            QFile::remove(vfPath);
            setCallMinimized(false);
            if (m_callState == "connected") {
                if (m_callType != "video") {
                    upgradeToVideoCall();
                } else if (!m_callCameraEnabled) {
                    toggleCamera();
                }
            } else {
                m_pendingCallVideo = true;
            }
        }
    }
    if (!m_activeThreadId.isEmpty()) {
        clearThreadNotification(m_activeThreadId);
        if (m_loggedIn && !m_appLocked && !m_activeThreadIsRequest) {
            QNetworkReply *readReply = postJson("/threads/" + m_activeThreadId + "/read", QVariantMap());
            connect(readReply, SIGNAL(finished()), readReply, SLOT(deleteLater()));
        }
    }
}

void Backend::onAppBackgrounded()
{
    m_appFullscreen = false;
    m_backgroundedAtMs = QDateTime::currentMSecsSinceEpoch();
    freezeStories();
    GifAnimator::clearCache();
    releaseUiForegroundLock();
    updateCallProximity();
    updateCallScreenIdleMode();
    if (m_callVideo) {
        m_callVideo->setDisplayActive(false);
    }
}

void Backend::onAppAsleep()
{
    m_appAsleep = true;
    freezeStories();
    releaseUiForegroundLock();
    if (m_callVideo) {
        m_callVideo->setDisplayActive(false);
    }
}

bool Backend::isDeviceUnlocked() const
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
    if (f.open(QIODevice::ReadOnly)) {
        const QByteArray raw = f.readAll();
        f.close();
        return raw.contains("isDeviceLocked::notLocked");
    }
    return !m_appAsleep;
}

void Backend::onDeviceLockStateChanged(bb::platform::DeviceLockState::Type newState)
{
    if (newState == bb::platform::DeviceLockState::Unlocked) {
        if (m_appFullscreen && !m_appAsleep) {
            acquireUiForegroundLock();
            if (m_callVideo) {
                m_callVideo->setDisplayActive(true);
            }
            if (!m_activeThreadId.isEmpty()) {
                clearThreadNotification(m_activeThreadId);
                if (m_loggedIn && !m_appLocked && !m_activeThreadIsRequest) {
                    QNetworkReply *readReply = postJson("/threads/" + m_activeThreadId + "/read", QVariantMap());
                    connect(readReply, SIGNAL(finished()), readReply, SLOT(deleteLater()));
                }
            }
        }
    } else if (newState == bb::platform::DeviceLockState::ScreenLocked ||
               newState == bb::platform::DeviceLockState::PasswordLocked ||
               newState == bb::platform::DeviceLockState::PinBlocked) {
        releaseUiForegroundLock();
        if (m_callVideo) {
            m_callVideo->setDisplayActive(false);
        }
    }
}

void Backend::onAppAwake()
{
    m_appAsleep = false;
    if (m_appFullscreen && isDeviceUnlocked()) {
        acquireUiForegroundLock();
        if (m_callVideo) {
            m_callVideo->setDisplayActive(true);
        }
        const QString vfPath = QDir::homePath() + "/lockcall_open_video.txt";
        if (QFile::exists(vfPath)) {
            QFile::remove(vfPath);
            setCallMinimized(false);
            if (m_callState == "connected") {
                if (m_callType != "video") {
                    upgradeToVideoCall();
                } else if (!m_callCameraEnabled) {
                    toggleCamera();
                }
            } else {
                m_pendingCallVideo = true;
            }
        }
    }
    updateCallScreenIdleMode();
}

void Backend::updateCallScreenIdleMode()
{
    if (!Application::instance()) {
        return;
    }
    Window *win = Application::instance()->mainWindow();
    if (!win) {
        return;
    }
    const bool keepAwake = !m_shuttingDown && (
        m_callState == "ringing" ||
        m_callState == "calling" ||
        m_callState == "ringing_out" ||
        (m_callState == "connected" && m_callType == "video"));
    win->setScreenIdleMode(keepAwake ? ScreenIdleMode::KeepAwake : ScreenIdleMode::Normal);
}

static QString hashLocalPin(const QString &pin)
{
    return QString::fromLatin1(
        QCryptographicHash::hash((QString("mx-pin-v1:") + pin).toUtf8(), QCryptographicHash::Sha1).toHex());
}

bool Backend::appLockEnabled() const { return m_appLockEnabled; }
bool Backend::appLocked() const { return m_appLocked; }
int Backend::appLockAutoSeconds() const { return m_appLockAutoSeconds; }

void Backend::setAppLockAutoSeconds(int seconds)
{
    if (seconds < 0) {
        seconds = 0;
    }
    if (m_appLockAutoSeconds == seconds) {
        return;
    }
    m_appLockAutoSeconds = seconds;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("security/autoLockSec", m_appLockAutoSeconds);
    settings.sync();
    emit appLockChanged();
}

bool Backend::setAppLockPin(const QString &pin)
{
    const QString clean = pin.trimmed();
    bool digitsOnly = true;
    for (int i = 0; i < clean.length(); ++i) {
        const ushort ch = clean.at(i).unicode();
        if (ch < '0' || ch > '9') {
            digitsOnly = false;
            break;
        }
    }
    if (clean.length() != 6 || !digitsOnly) {
        emit toast(trKey("pinTooShort"));
        return false;
    }
    m_appLockPinHash = hashLocalPin(clean);
    m_appLockEnabled = true;
    m_appLocked = false;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.setValue("security/pinHash", m_appLockPinHash);
    settings.sync();
    emit appLockChanged();
    emit toast(trKey("pinSaved"));
    return true;
}

bool Backend::disableAppLock(const QString &currentPin)
{
    if (!m_appLockEnabled) {
        return true;
    }
    if (hashLocalPin(currentPin.trimmed()) != m_appLockPinHash) {
        emit toast(trKey("wrongPin"));
        return false;
    }
    m_appLockPinHash.clear();
    m_appLockEnabled = false;
    m_appLocked = false;
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.remove("security/pinHash");
    settings.sync();
    emit appLockChanged();
    emit toast(trKey("pinDisabled"));
    return true;
}

bool Backend::unlockApp(const QString &pin)
{
    if (!m_appLocked) {
        return true;
    }
    if (hashLocalPin(pin.trimmed()) != m_appLockPinHash) {
        emit toast(trKey("wrongPin"));
        return false;
    }
    m_appLocked = false;
    m_backgroundedAtMs = 0;
    emit appLockChanged();
    return true;
}

void Backend::lockAppNow()
{
    if (!m_appLockEnabled || m_appLocked) {
        return;
    }
    m_appLocked = true;
    emit appLockChanged();
}

void Backend::flushOutboxQueue()
{
    if (!m_loggedIn || !m_connected || m_outboxFlushing || m_outboxQueue.isEmpty()) {
        return;
    }
    const QVariantMap item = m_outboxQueue.first().toMap();
    const QString tid = item.value("thread_id").toString();
    const QString text = item.value("text").toString();
    const QString outboxId = item.value("id").toString();
    const QString replyTo = item.value("reply_to_id").toString();
    const QVariantList mentions = item.value("mentions").toList();
    if (tid.isEmpty() || text.isEmpty()) {
        m_outboxQueue.removeFirst();
        QSettings settings("Nhatu3rn", "Messenger10");
        settings.setValue("outbox/queue", m_outboxQueue);
        settings.sync();
        if (!m_outboxQueue.isEmpty()) {
            QTimer::singleShot(100, this, SLOT(flushOutboxQueue()));
        }
        return;
    }
    QVariantMap body;
    body.insert("text", text);
    if (!replyTo.isEmpty()) {
        body.insert("reply_to_id", replyTo);
    }
    if (!mentions.isEmpty()) {
        body.insert("mentions", mentions);
    }
    m_outboxFlushing = true;
    QNetworkReply *reply = postJson("/threads/" + tid + "/send", body);
    reply->setProperty("send_thread_id", tid);
    reply->setProperty("send_text", text);
    reply->setProperty("send_reply_to", replyTo);
    reply->setProperty("send_pending_id", outboxId);
    reply->setProperty("send_outbox_id", outboxId);
    connect(reply, SIGNAL(finished()), this, SLOT(onSendFinished()));
}

void Backend::exportActiveThread()
{
    if (m_activeThreadId.isEmpty() || m_rawMessages.isEmpty()) {
        emit toast(trKey("exportChatEmpty"));
        return;
    }
    const QString docDir = "/accounts/1000/shared/documents";
    QDir().mkpath(docDir);
    QString safeName = m_activeThreadName.trimmed();
    for (int i = 0; i < safeName.size(); ++i) {
        const QChar ch = safeName.at(i);
        if (!ch.isLetterOrNumber() && ch != '_' && ch != '-') {
            safeName[i] = '_';
        }
    }
    if (safeName.isEmpty()) {
        safeName = m_activeThreadId;
    }
    const QString fileName = QString("MessengerX_%1_%2.txt")
        .arg(safeName.left(32))
        .arg(QDateTime::currentDateTime().toString("yyyyMMdd-HHmm"));
    QFile f(docDir + "/" + fileName);
    if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate | QIODevice::Text)) {
        emit toast(f.errorString());
        return;
    }
    for (int i = m_rawMessages.size() - 1; i >= 0; --i) {
        const QVariantMap msg = m_rawMessages.at(i);
        const QString ts = QDateTime::fromMSecsSinceEpoch(msg.value("timestamp_ms").toLongLong()).toString("yyyy-MM-dd HH:mm");
        const QString sender = msg.value("is_self").toBool()
            ? (m_userName.isEmpty() ? QString("Me") : m_userName)
            : msg.value("sender_name").toString();
        QString body = msg.value("text").toString().trimmed();
        if (body.isEmpty()) {
            if (!msg.value("file_name").toString().isEmpty()) {
                body = "[" + msg.value("file_name").toString() + "]";
            } else if (!msg.value("image_url").toString().isEmpty()) {
                body = "[Image]";
            } else if (!msg.value("link_url").toString().isEmpty()) {
                body = msg.value("link_url").toString();
            }
        }
        const QByteArray line = QString("[%1] %2: %3\n").arg(ts, sender, body).toUtf8();
        f.write(line);
    }
    f.flush();
    f.close();
    emit toast(trKey("exportChatSaved") + ": " + fileName);
}

void Backend::tryOpenPendingThread()
{
    if (m_pendingOpenThreadId.isEmpty() || !m_loggedIn || m_allThreads.isEmpty()) {
        return;
    }
    const QString tid = m_pendingOpenThreadId;
    m_pendingOpenThreadId.clear();
    QVariantMap thread = findThreadById(tid);
    const QString name = thread.value("name").toString().isEmpty() ? QString("Chat") : thread.value("name").toString();
    const bool enc = thread.value("encrypted").toBool();
    clearThreadNotification(tid);
    emit openThreadRequested(tid, name, enc);
}

static QString extractThreadIdFromInvoke(const bb::system::InvokeRequest &req)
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

void Backend::onInvoked(const bb::system::InvokeRequest &req)
{
    const QString action = req.action();
    if (action == QLatin1String(HubIntegration::ACTION_MARK_READ)) {
        const QString tid = extractThreadIdFromInvoke(req);
        if (!tid.isEmpty()) {
            clearThreadNotification(tid);
            if (m_loggedIn) {
                QNetworkReply *readReply = postJson("/threads/" + tid + "/read", QVariantMap());
                connect(readReply, SIGNAL(finished()), readReply, SLOT(deleteLater()));
            }
        }
        return;
    }
    if (action == QLatin1String(HubIntegration::ACTION_MARK_UNREAD)) {
        const QString tid = extractThreadIdFromInvoke(req);
        if (!tid.isEmpty() && m_hub) {
            m_hub->markThreadUnread(tid);
        }
        return;
    }
    if (action == QLatin1String(HubIntegration::ACTION_DELETE)) {
        const QString tid = extractThreadIdFromInvoke(req);
        if (!tid.isEmpty() && m_hub) {
            m_hub->removeThreadItem(tid);
        }
        return;
    }
    if (action == "bb.action.OPEN" || action == "bb.action.VIEW") {
        const QString tid = extractThreadIdFromInvoke(req);
        if (tid == QLatin1String("call_open")) {
            dismissIncomingCallDialog();
            if (m_callMinimized) {
                setCallMinimized(false);
            }
            return;
        }
        if (tid == QLatin1String("call_video")) {
            QFile::remove(QDir::homePath() + "/lockcall_open_video.txt");
            dismissIncomingCallDialog();
            setCallMinimized(false);
            if (m_callState == "connected") {
                if (m_callType != "video") {
                    upgradeToVideoCall();
                } else if (!m_callCameraEnabled) {
                    toggleCamera();
                }
            } else {
                m_pendingCallVideo = true;
            }
            return;
        }
        if (tid == QLatin1String("call_accept")) {
            if (m_daemonReady) {
                if (m_callState.isEmpty() || m_callState == "ringing") {
                    acceptCall();
                }
            } else {
                m_pendingCallAccept = true;
            }
            return;
        }
        if (tid.isEmpty()) {
            return;
        }
        if (m_loggedIn && !m_allThreads.isEmpty()) {
            QVariantMap thread = findThreadById(tid);
            const QString name = thread.value("name").toString().isEmpty() ? QString("Chat") : thread.value("name").toString();
            const bool enc = thread.value("encrypted").toBool();
            clearThreadNotification(tid);
            emit openThreadRequested(tid, name, enc);
        } else {
            m_pendingOpenThreadId = tid;
        }
        return;
    }
    if (action == "bb.action.SHARE") {
        QString path;
        QString text;
        if (req.mimeType().startsWith("filelist/")) {
            JsonDataAccess jda;
            const QVariantList list = jda.loadFromBuffer(req.data()).toList();
            for (int i = 0; i < list.size(); ++i) {
                const QString uri = list.at(i).toMap().value("uri").toString();
                if (uri.startsWith("file://")) {
                    path = QUrl::fromPercentEncoding(uri.mid(7).toUtf8());
                    break;
                }
            }
        } else if (req.uri().scheme() == "file") {
            path = req.uri().toLocalFile();
        } else {
            text = QString::fromUtf8(req.data()).trimmed();
            if (text.isEmpty() && req.uri().isValid()) {
                text = req.uri().toString().trimmed();
            }
        }

        if (path.isEmpty() && text.isEmpty()) {
            return;
        }
        m_pendingSharePath = path;
        m_pendingShareText = text;
        if (!path.isEmpty()) {
            m_pendingShareLabel = QFileInfo(path).fileName();
            if (m_pendingShareLabel.isEmpty()) {
                m_pendingShareLabel = path;
            }
        } else {
            m_pendingShareLabel = text.length() > 48 ? (text.left(48) + "...") : text;
        }
        emit shareChanged();
    }
}

void Backend::clearPendingShare()
{
    if (m_pendingSharePath.isEmpty() && m_pendingShareText.isEmpty() && m_pendingShareLabel.isEmpty()) {
        return;
    }
    m_pendingSharePath.clear();
    m_pendingShareText.clear();
    m_pendingShareLabel.clear();
    emit shareChanged();
}

void Backend::sendPendingShareToActiveThread()
{
    if (m_activeThreadId.isEmpty()) {
        return;
    }
    const QString path = m_pendingSharePath;
    const QString text = m_pendingShareText;
    clearPendingShare();
    if (!path.isEmpty()) {
        sendMedia(path);
    } else if (!text.isEmpty()) {
        sendMessage(text);
    }
}

QString Backend::formatTimestamp(qint64 ms, bool dateIfOlder) const
{
    if (ms <= 0) {
        return QString();
    }
    const QDateTime dt = QDateTime::fromMSecsSinceEpoch(ms);
    const QDate d = dt.date();
    const QDate today = QDate::currentDate();
    const QString hhmm = dt.toString("HH:mm");
    const int daysAgo = d.daysTo(today);
    if (daysAgo == 0) {
        return hhmm;
    }
    if (daysAgo == 1) {
        return trKey("yesterday") + " " + hhmm;
    }
    if (daysAgo >= 2 && daysAgo <= 6) {
        static const char *const kWeekdayKeys[7] = {
            "weekdayMon", "weekdayTue", "weekdayWed", "weekdayThu",
            "weekdayFri", "weekdaySat", "weekdaySun"
        };
        const int dow = d.dayOfWeek();
        if (dow >= 1 && dow <= 7) {
            return trKey(kWeekdayKeys[dow - 1]) + " " + hhmm;
        }
    }
    if (dateIfOlder) {
        return d.year() == today.year() ? dt.toString("dd/MM") : dt.toString("dd/MM/yyyy");
    }
    return d.year() == today.year() ? dt.toString("dd/MM HH:mm") : dt.toString("dd/MM/yyyy HH:mm");
}
