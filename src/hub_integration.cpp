#include "hub_integration.h"

#include <bb/pim/unified/unified_data_source.h>
#include <bb/platform/NotificationDefaultApplicationSettings>
#include <bb/platform/NotificationPolicy>
#include <bb/platform/NotificationPriorityPolicy>

#include <QByteArray>
#include <QDateTime>
#include <QDebug>
#include <QDir>
#include <QLatin1String>
#include <QSettings>
#include <QStringList>

#include <cstring>
#include <errno.h>
#include <fcntl.h>
#include <unistd.h>

static const char *HUB_ICON_FILE        = "ic_hub_bw.png";
static const char *HUB_ICON_UNREAD_FILE = "ic_hub_unread_bw.png";
static const char *HUB_ICON_IN_UNREAD   = "ic_hub_in_unread_logo.png";
static const char *HUB_ICON_IN_READ     = "ic_hub_out_sent_bw.png";
static const char *HUB_ICON_OUT_SENT    = "ic_hub_out_sent_bw.png";
static const char *HUB_ICON_OPEN        = "ic_hub_open_bw.png";
static const char *HUB_ICON_MARK_READ   = "ic_hub_mark_read_bw.png";
static const char *HUB_ICON_MARK_UNREAD = "ic_hub_mark_unread_bw.png";

// Do NOT change HUB_SERVICE_URL or HUB_INVOKE_TARGET: changing UDS IDs leaves ghost Hub accounts on BB10.
static const char *HUB_SERVICE_URL    = "com.NhatLee.MessengerX.hub";
static const char *HUB_INVOKE_TARGET  = "com.NhatLee.MessengerX";
static const char *HUB_SERVICE_TARGET = "com.NhatLee.MessengerX.service";
static const char *HUB_MIME_TYPE      = "application/vnd.messengerx.hub.chat";
static const long long HUB_CATEGORY_ID = 1;
static const int HUB_SCHEMA_VERSION   = 11;

static const unsigned int HUB_CONTEXT_STATE_READ   = 0x01;
static const unsigned int HUB_CONTEXT_STATE_UNREAD = 0x02;

const char *HubIntegration::ACTION_OPEN        = "bb.action.OPEN";
const char *HubIntegration::ACTION_MARK_READ   = "bb.action.MARKREAD";
const char *HubIntegration::ACTION_MARK_UNREAD = "bb.action.MARKUNREAD";
const char *HubIntegration::ACTION_DELETE      = "bb.action.DELETE";

extern char *__progname;

static QString appIdFromHomePath()
{
    const QStringList parts = QDir::homePath().split(QLatin1Char('/'), QString::SkipEmptyParts);
    if (parts.size() >= 2 && parts.last() == QLatin1String("data")) {
        return parts.at(parts.size() - 2);
    }
    return QString::fromLatin1(__progname);
}

QString HubIntegration::publicAssetPath()
{
    return QString("/apps/%1/public/res_hub/").arg(appIdFromHomePath());
}

static bool isDigitsOnly(const QString &s)
{
    if (s.length() < 5) {
        return false;
    }
    for (int i = 0; i < s.length(); ++i) {
        const ushort uc = s.at(i).unicode();
        if (uc < '0' || uc > '9') {
            return false;
        }
    }
    return true;
}

bool HubIntegration::isPlaceholderTitle(const QString &title)
{
    const QString t = title.trimmed();
    if (t.isEmpty() || t == QLatin1String("MessengerX")) {
        return true;
    }
    if (isDigitsOnly(t)) {
        return true;
    }
    static const char *const kPrefixes[] = {"User ", "Chat ", "Thread ", "ID: "};
    for (unsigned i = 0; i < sizeof(kPrefixes) / sizeof(kPrefixes[0]); ++i) {
        const int plen = static_cast<int>(std::strlen(kPrefixes[i]));
        if (t.startsWith(QLatin1String(kPrefixes[i])) && isDigitsOnly(t.mid(plen).trimmed())) {
            return true;
        }
    }
    return false;
}

static int registerItemAction(void *udsHandle,
                              long long accountId,
                              const char *action,
                              const char *target,
                              const char *type,
                              const char *mimeType,
                              const char *icon,
                              const char *title,
                              unsigned int contextMask,
                              uds_placement_type_t placement)
{
    uds_item_action_data_t *a = uds_item_action_data_create();
    uds_item_action_data_set_action(a, action);
    uds_item_action_data_set_target(a, target);
    uds_item_action_data_set_type(a, type);
    uds_item_action_data_set_title(a, title);
    uds_item_action_data_set_image_source(a, icon);
    uds_item_action_data_set_mime_type(a, mimeType);
    uds_item_action_data_set_placement(a, placement);
    uds_item_action_data_set_context_mask(a, contextMask);
    int rc = uds_register_item_context_action(static_cast<uds_context_t>(udsHandle), accountId, a);
    uds_item_action_data_destroy(a);
    return rc;
}

static bool addHubCategory(void *udsHandle, long long accountId, long long categoryId, const char *name)
{
    uds_category_data_t *category = uds_category_data_create();
    uds_category_data_set_id(category, categoryId);
    uds_category_data_set_account_id(category, accountId);
    uds_category_data_set_name(category, name);
    uds_context_t ctx = static_cast<uds_context_t>(udsHandle);
    int rc = uds_category_added(ctx, category);
    if (rc != UDS_SUCCESS) {
        rc = uds_category_updated(ctx, category);
    }
    uds_category_data_destroy(category);
    return rc == UDS_SUCCESS;
}

HubIntegration::HubIntegration(QObject *parent)
    : QObject(parent)
    , m_udsHandle(0)
    , m_ready(false)
    , m_accountUnread(false)
    , m_initAttempted(false)
    , m_lastInitAttemptMs(0)
{
}

HubIntegration::~HubIntegration()
{
    dropConnection();
}

void HubIntegration::dropConnection()
{
    if (m_udsHandle) {
        uds_context_t h = static_cast<uds_context_t>(m_udsHandle);
        uds_close(&h);
        m_udsHandle = 0;
    }
    m_ready = false;
    m_accountUnread = false;
}

bool HubIntegration::isReady() const
{
    return m_ready;
}

namespace {

class HubInitFileLock {
public:
    HubInitFileLock() : m_fd(-1) {
        const QByteArray path = (QDir::homePath() + "/hub_init.lock").toLocal8Bit();
        m_fd = ::open(path.constData(), O_RDWR | O_CREAT, 0600);
        if (m_fd < 0) {
            return;
        }
        struct flock fl;
        std::memset(&fl, 0, sizeof(fl));
        fl.l_type = F_WRLCK;
        fl.l_whence = SEEK_SET;
        fl.l_start = 0;
        fl.l_len = 0;
        while (::fcntl(m_fd, F_SETLKW, &fl) == -1 && errno == EINTR) {
        }
    }
    ~HubInitFileLock() {
        if (m_fd >= 0) {
            ::close(m_fd);
            m_fd = -1;
        }
    }
private:
    int m_fd;
};

} // namespace

void HubIntegration::ensureNotificationDefaults()
{
    static bool s_applied = false;
    if (s_applied) {
        return;
    }
    s_applied = true;
    bb::platform::NotificationDefaultApplicationSettings settings;
    settings.setPreview(bb::platform::NotificationPriorityPolicy::Allow);
    settings.setSound(bb::platform::NotificationPolicy::Allow);
    settings.setVibrate(bb::platform::NotificationPolicy::Allow);
    settings.setLed(bb::platform::NotificationPolicy::Allow);
    settings.apply();
}

bool HubIntegration::init()
{
    return initInternal(false);
}

bool HubIntegration::initInternal(bool forceRegister)
{
    ensureNotificationDefaults();
    if (m_ready) {
        return true;
    }
    const qint64 nowMs = QDateTime::currentMSecsSinceEpoch();
    if (!forceRegister && m_initAttempted && (nowMs - m_lastInitAttemptMs) < 15000) {
        return false;
    }
    m_initAttempted = true;
    m_lastInitAttemptMs = nowMs;
    // Serialize UDS client/account setup between UI and Headless to avoid duplicate Hub registrations.
    HubInitFileLock lock;
    dropConnection();

    uds_context_t handle = 0;
    int rc = uds_init(&handle, false);
    if (rc != UDS_SUCCESS || !handle) {
        qWarning() << "[Hub] uds_init failed, rc=" << rc;
        return false;
    }
    m_udsHandle = handle;

    const QString assetPath = publicAssetPath();
    rc = uds_register_client(m_udsHandle, HUB_SERVICE_URL, "", assetPath.toUtf8().constData());
    if (rc != UDS_SUCCESS) {
        qWarning() << "[Hub] uds_register_client failed, rc=" << rc;
        dropConnection();
        return false;
    }

    const int regStatus = uds_get_service_status(m_udsHandle);
    QSettings settings("Nhatu3rn", "Messenger10");
    settings.sync();
    const int prevSchema = settings.value("hubSchemaVer", 0).toInt();
    if (!forceRegister && regStatus == UDS_REGISTRATION_EXISTS && prevSchema == HUB_SCHEMA_VERSION) {
        m_ready = true;
        qDebug() << "[Hub] reusing existing UDS account" << ACCOUNT_ID;
        return true;
    }

    uds_account_data_t *account = uds_account_data_create();
    uds_account_data_set_id(account, ACCOUNT_ID);
    uds_account_data_set_name(account, "MessengerX");
    uds_account_data_set_description(account, "Facebook Messenger");
    uds_account_data_set_icon(account, HUB_ICON_FILE);
    uds_account_data_set_locked_icon(account, HUB_ICON_FILE);
    uds_account_data_set_target_name(account, HUB_INVOKE_TARGET);
    uds_account_data_set_supports_compose(account, false);
    uds_account_data_set_type(account, UDS_ACCOUNT_TYPE_IM);

    bool rebuiltFresh = false;
    for (int attempt = 0; attempt < 3; ++attempt) {
        rc = uds_account_updated(m_udsHandle, account);
        if (rc != UDS_SUCCESS) {
            rc = uds_account_added(m_udsHandle, account);
            rebuiltFresh = (rc == UDS_SUCCESS);
        }
        if (rc != 505) { // HUB_ERROR_TIMEOUT
            break;
        }
        ::usleep(250000);
    }
    uds_account_data_destroy(account);

    if (rc != UDS_SUCCESS) {
        qWarning() << "[Hub] account update/add failed, rc=" << rc;
        dropConnection();
        return false;
    }

    m_ready = true;
    if (rebuiltFresh) {
        settings.remove("hubItems");
    }
    settings.setValue("hubSchemaVer", HUB_SCHEMA_VERSION);
    settings.sync();

    addHubCategory(m_udsHandle, ACCOUNT_ID, HUB_CATEGORY_ID, "MessengerX");

    registerItemAction(m_udsHandle, ACCOUNT_ID, ACTION_OPEN, HUB_INVOKE_TARGET,
                       "application", HUB_MIME_TYPE, HUB_ICON_OPEN, "Open in MessengerX",
                       HUB_CONTEXT_STATE_READ | HUB_CONTEXT_STATE_UNREAD, UDS_PLACEMENT_DEFAULT);
    registerItemAction(m_udsHandle, ACCOUNT_ID, ACTION_MARK_READ, HUB_SERVICE_TARGET,
                       "service", HUB_MIME_TYPE, HUB_ICON_MARK_READ, "Mark Read",
                       HUB_CONTEXT_STATE_UNREAD, UDS_PLACEMENT_DEFAULT);
    registerItemAction(m_udsHandle, ACCOUNT_ID, ACTION_MARK_UNREAD, HUB_SERVICE_TARGET,
                       "service", HUB_MIME_TYPE, HUB_ICON_MARK_UNREAD, "Mark Unread",
                       HUB_CONTEXT_STATE_READ, UDS_PLACEMENT_DEFAULT);

    if (!rebuiltFresh) {
        settings.beginGroup("hubItems");
        const QStringList ids = settings.childGroups();
        settings.endGroup();
        for (int i = 0; i < ids.size(); ++i) {
            const QString tid = ids.at(i);
            if (ensureState(tid)) {
                submitInboxItem(tid, m_items[tid], false, false);
            }
        }
    }

    qDebug() << "[Hub] registered UDS account" << ACCOUNT_ID << "assets=" << assetPath;
    return true;
}

static int submitAccountData(void *udsHandle, long long accountId, const char *invokeTarget, bool unread)
{
    uds_account_data_t *account = uds_account_data_create();
    uds_account_data_set_id(account, accountId);
    uds_account_data_set_name(account, "MessengerX");
    uds_account_data_set_description(account, "Facebook Messenger");
    const char *accIcon = unread ? HUB_ICON_UNREAD_FILE : HUB_ICON_FILE;
    uds_account_data_set_icon(account, accIcon);
    uds_account_data_set_locked_icon(account, accIcon);
    uds_account_data_set_target_name(account, invokeTarget);
    uds_account_data_set_supports_compose(account, false);
    uds_account_data_set_type(account, UDS_ACCOUNT_TYPE_IM);
    const int rc = uds_account_updated(udsHandle, account);
    uds_account_data_destroy(account);
    return rc;
}

void HubIntegration::setAccountUnread(bool unread)
{
    if (!m_ready) {
        return;
    }
    QSettings s("Nhatu3rn", "Messenger10");
    s.sync();
    const bool hasPersisted = s.contains("hubAccountUnread");
    const bool persistedUnread = s.value("hubAccountUnread", false).toBool();
    if (hasPersisted && persistedUnread == unread && m_accountUnread == unread) {
        return;
    }
    int rc = submitAccountData(m_udsHandle, ACCOUNT_ID, HUB_INVOKE_TARGET, unread);
    if (rc != UDS_SUCCESS) {
        qWarning() << "[Hub] setAccountUnread failed rc=" << rc << "- reconnecting";
        dropConnection();
        m_initAttempted = false;
        if (initInternal(false)) {
            rc = submitAccountData(m_udsHandle, ACCOUNT_ID, HUB_INVOKE_TARGET, unread);
        }
    }
    if (rc == UDS_SUCCESS) {
        m_accountUnread = unread;
        s.setValue("hubAccountUnread", unread);
        s.sync();
    }
}

bool HubIntegration::anyUnread() const
{
    QSettings s("Nhatu3rn", "Messenger10");
    s.sync();
    s.beginGroup("hubItems");
    const QStringList ids = s.childGroups();
    for (int i = 0; i < ids.size(); ++i) {
        if (s.value(ids.at(i) + "/unread", 0).toInt() > 0) {
            return true;
        }
    }
    return false;
}

bool HubIntegration::ensureState(const QString &threadId)
{
    QSettings s("Nhatu3rn", "Messenger10");
    s.sync();
    s.beginGroup("hubItems");
    s.beginGroup(threadId);
    if (!s.contains("title")) {
        m_items.remove(threadId);
        return false;
    }
    ThreadItemState st;
    st.title = s.value("title").toString();
    st.preview = s.value("preview").toString();
    st.timestampMs = s.value("ts").toLongLong();
    st.outState = s.value("outState", -1).toInt();
    st.unread = s.value("unread", 0).toInt();
    st.total = s.value("total", qMax(st.unread, 1)).toInt();
    m_items.insert(threadId, st);
    return true;
}

void HubIntegration::saveState(const QString &threadId)
{
    if (!m_items.contains(threadId)) {
        return;
    }
    const ThreadItemState &st = m_items[threadId];
    QSettings s("Nhatu3rn", "Messenger10");
    s.beginGroup("hubItems");
    s.beginGroup(threadId);
    s.setValue("title", st.title);
    s.setValue("preview", st.preview);
    s.setValue("ts", st.timestampMs);
    s.setValue("outState", st.outState);
    s.setValue("unread", st.unread);
    s.setValue("total", st.total);
    s.sync();
}

void HubIntegration::forgetState(const QString &threadId)
{
    QSettings s("Nhatu3rn", "Messenger10");
    s.beginGroup("hubItems");
    s.remove(threadId);
    s.sync();
    m_items.remove(threadId);
}

int HubIntegration::submitInboxItemRaw(const QString &threadId, const ThreadItemState &st, bool notify, bool allowAdd)
{
    if (!m_udsHandle) {
        return -1;
    }
    const QByteArray idUtf8 = threadId.toUtf8();
    const QByteArray titleUtf8 = st.title.toUtf8();
    const QByteArray previewUtf8 = st.preview.toUtf8();

    const char *icon = (st.unread > 0)
        ? HUB_ICON_IN_UNREAD
        : ((st.outState > 0) ? HUB_ICON_OUT_SENT : HUB_ICON_IN_READ);

    uds_inbox_item_data_t *item = uds_inbox_item_data_create();
    uds_inbox_item_data_set_account_id(item, ACCOUNT_ID);
    uds_inbox_item_data_set_source_id(item, const_cast<char *>(idUtf8.constData()));
    uds_inbox_item_data_set_name(item, titleUtf8.constData());
    uds_inbox_item_data_set_description(item, previewUtf8.constData());
    uds_inbox_item_data_set_icon(item, icon);
    uds_inbox_item_data_set_mime_type(item, HUB_MIME_TYPE);
    uds_inbox_item_data_set_category_id(item, HUB_CATEGORY_ID);
    uds_inbox_item_data_set_timestamp(item, st.timestampMs);
    uds_inbox_item_data_set_unread_count(item, st.unread);
    uds_inbox_item_data_set_total_count(item, qMax(st.total, qMax(st.unread, 1)));
    uds_inbox_item_data_set_context_state(item, st.unread > 0 ? HUB_CONTEXT_STATE_UNREAD : HUB_CONTEXT_STATE_READ);
    uds_inbox_item_data_set_notification_state(item, notify);

    int rc = uds_item_updated(m_udsHandle, item);
    if (rc != UDS_SUCCESS && allowAdd) {
        rc = uds_item_added(m_udsHandle, item);
    }
    uds_inbox_item_data_destroy(item);
    return rc;
}

bool HubIntegration::submitInboxItem(const QString &threadId, const ThreadItemState &st, bool notify, bool allowAdd)
{
    int rc = submitInboxItemRaw(threadId, st, notify, allowAdd);
    if (rc == UDS_SUCCESS) {
        return true;
    }
    if (!allowAdd) {
        return false;
    }

    qWarning() << "[Hub] submitInboxItem failed rc=" << rc << "tid=" << threadId << "- reconnecting";
    dropConnection();
    m_initAttempted = false;
    if (initInternal(false)) {
        rc = submitInboxItemRaw(threadId, st, notify, allowAdd);
        if (rc == UDS_SUCCESS) {
            return true;
        }
    }

    qWarning() << "[Hub] submitInboxItem retry failed rc=" << rc << "- force re-registering account";
    dropConnection();
    if (initInternal(true)) {
        rc = submitInboxItemRaw(threadId, st, notify, allowAdd);
        if (rc == UDS_SUCCESS) {
            return true;
        }
    }

    qWarning() << "[Hub] submitInboxItem failed permanently rc=" << rc << "tid=" << threadId;
    dropConnection();
    return false;
}

bool HubIntegration::publishState(const QString &threadId, bool notify, bool allowAdd)
{
    if (!init() || !ensureState(threadId)) {
        return false;
    }
    return submitInboxItem(threadId, m_items[threadId], notify, allowAdd);
}

bool HubIntegration::upsertThreadItem(const QString &threadId,
                                      const QString &title,
                                      const QString &preview,
                                      qint64 timestampMs,
                                      bool notify)
{
    if (threadId.isEmpty() || !init()) {
        return false;
    }
    ensureState(threadId);
    ThreadItemState st = m_items.value(threadId);
    QString cleanTitle = title.trimmed();
    if (isPlaceholderTitle(cleanTitle)) {
        const QString existingTitle = st.title.trimmed();
        cleanTitle = isPlaceholderTitle(existingTitle) ? QString("MessengerX") : existingTitle;
    }
    st.title = cleanTitle;
    st.preview = preview;
    st.timestampMs = (timestampMs > 0) ? timestampMs : QDateTime::currentMSecsSinceEpoch();
    st.outState = -1;
    st.unread = st.unread + 1;
    st.total = qMax(st.total + 1, st.unread);

    if (!submitInboxItem(threadId, st, notify, true)) {
        return false;
    }
    setAccountUnread(true);
    m_items[threadId] = st;
    saveState(threadId);
    return true;
}

void HubIntegration::updateThreadTitle(const QString &threadId, const QString &title)
{
    const QString clean = title.trimmed();
    if (threadId.isEmpty() || isPlaceholderTitle(clean) || !init() || !ensureState(threadId)) {
        return;
    }
    const QString cur = m_items[threadId].title.trimmed();
    bool needsFix = isPlaceholderTitle(cur);
    if (!needsFix) {
        const int inPos = cur.indexOf(QLatin1String(" in "));
        if (inPos > 0) {
            if (isPlaceholderTitle(cur.left(inPos))) {
                needsFix = true;
            }
        } else if (cur != clean) {
            needsFix = true;
        }
    }
    if (!needsFix || cur == clean) {
        return;
    }
    m_items[threadId].title = clean;
    saveState(threadId);
    publishState(threadId, false, false);
}

void HubIntegration::markThreadRead(const QString &threadId)
{
    if (threadId.isEmpty() || !init()) {
        return;
    }
    if (ensureState(threadId) && m_items[threadId].unread > 0) {
        m_items[threadId].unread = 0;
        saveState(threadId);
        publishState(threadId, false, false);
    }
    if (!anyUnread()) {
        setAccountUnread(false);
    }
}

void HubIntegration::syncThreadRead(const QString &threadId, qint64 upToTimestampMs)
{
    if (threadId.isEmpty() || !init() || !ensureState(threadId)) {
        return;
    }
    ThreadItemState &st = m_items[threadId];
    if (st.unread <= 0) {
        return;
    }
    if (upToTimestampMs > 0 && st.timestampMs > upToTimestampMs) {
        return;
    }
    st.unread = 0;
    saveState(threadId);
    publishState(threadId, false, false);
    if (!anyUnread()) {
        setAccountUnread(false);
    }
}

void HubIntegration::markThreadUnread(const QString &threadId)
{
    if (threadId.isEmpty() || !init() || !ensureState(threadId)) {
        return;
    }
    if (m_items[threadId].unread < 1) {
        m_items[threadId].unread = 1;
    }
    if (m_items[threadId].total < 1) {
        m_items[threadId].total = 1;
    }
    setAccountUnread(true);
    saveState(threadId);
    publishState(threadId, false, true);
}

void HubIntegration::noteOutgoing(const QString &threadId, const QString &preview, qint64 timestampMs)
{
    if (threadId.isEmpty() || !ensureState(threadId)) {
        return;
    }
    ThreadItemState &st = m_items[threadId];
    if (!preview.isEmpty()) {
        st.preview = preview;
    }
    st.timestampMs = (timestampMs > 0) ? timestampMs : QDateTime::currentMSecsSinceEpoch();
    st.unread = 0;
    st.outState = 1;
    saveState(threadId);
    publishState(threadId, false, false);
    if (!anyUnread()) {
        setAccountUnread(false);
    }
}

void HubIntegration::removeThreadItem(const QString &threadId)
{
    if (threadId.isEmpty()) {
        return;
    }
    const bool tracked = (threadId == QLatin1String("call_open")) || m_items.contains(threadId) || ensureState(threadId);
    if (!tracked) {
        return;
    }
    if (init()) {
        const QByteArray idUtf8 = threadId.toUtf8();
        uds_item_removed(m_udsHandle, ACCOUNT_ID, const_cast<char *>(idUtf8.constData()));
    }
    forgetState(threadId);
    if (!anyUnread()) {
        setAccountUnread(false);
    }
}

void HubIntegration::clearAllItems()
{
    if (init()) {
        int rc = uds_items_removed_mimetype(m_udsHandle, ACCOUNT_ID, HUB_MIME_TYPE);
        if (rc != UDS_SUCCESS) {
            dropConnection();
            m_initAttempted = false;
            if (initInternal(false)) {
                uds_items_removed_mimetype(m_udsHandle, ACCOUNT_ID, HUB_MIME_TYPE);
            }
        }
        setAccountUnread(false);
    }
    m_items.clear();
    QSettings s("Nhatu3rn", "Messenger10");
    s.remove("hubItems");
    s.setValue("hubAccountUnread", false);
    s.sync();
}

static bool isGenericMediaPlaceholder(const QString &text)
{
    const QString lower = text.trimmed().toLower();
    return lower == QLatin1String("[image]")
        || lower == QLatin1String("[photo]")
        || lower == QLatin1String("[e2ee image]")
        || lower == QLatin1String("[video]")
        || lower == QLatin1String("[e2ee video]")
        || lower == QLatin1String("[attachment]")
        || lower == QLatin1String("[e2ee attachment]")
        || lower == QLatin1String("[audio]")
        || lower == QLatin1String("[e2ee audio]")
        || lower == QLatin1String("[file]")
        || lower == QLatin1String("[e2ee file]")
        || lower == QLatin1String("[sticker]")
        || lower == QLatin1String("[gif]");
}

QString HubIntegration::formatNotificationBody(const QVariantMap &msg)
{
    QString text = msg.value("text").toString().trimmed();
    if (isGenericMediaPlaceholder(text)) {
        text.clear();
    }
    const QString kind = msg.value("kind").toString().trimmed().toLower();
    const QString fileName = msg.value("file_name").toString().trimmed();
    const QString fileMime = msg.value("file_mime").toString().trimmed().toLower();
    const QString filePath = msg.value("file_path").toString().trimmed();
    const QString imgPath = msg.value("image_path").toString().trimmed();
    const QString lowerName = fileName.toLower();
    const QString lowerPath = filePath.toLower();
    const QString lowerImg = imgPath.toLower();
    const QString linkTitle = msg.value("link_title").toString().trimmed();
    const QString linkUrl = msg.value("link_url").toString().trimmed();
    const bool hasImg = !imgPath.isEmpty() || !msg.value("image_url").toString().isEmpty();
    const bool hasFile = !filePath.isEmpty();
    const bool isGif = msg.value("is_gif").toBool()
        || kind == QLatin1String("gif")
        || fileMime == QLatin1String("image/gif")
        || lowerImg.endsWith(QLatin1String(".gif"))
        || lowerName.endsWith(QLatin1String(".gif"))
        || lowerPath.endsWith(QLatin1String(".gif"));
    const bool isVideo = !isGif && (msg.value("is_video").toBool()
        || kind == QLatin1String("video")
        || fileMime.startsWith(QLatin1String("video/"))
        || lowerName.endsWith(QLatin1String(".mp4")) || lowerName.endsWith(QLatin1String(".mov"))
        || lowerName.endsWith(QLatin1String(".m4v")) || lowerName.endsWith(QLatin1String(".3gp"))
        || lowerName.endsWith(QLatin1String(".webm")) || lowerName.endsWith(QLatin1String(".mkv"))
        || lowerPath.endsWith(QLatin1String(".mp4")) || lowerPath.endsWith(QLatin1String(".mov"))
        || lowerPath.endsWith(QLatin1String(".m4v")) || lowerPath.endsWith(QLatin1String(".3gp"))
        || lowerPath.endsWith(QLatin1String(".webm")) || lowerPath.endsWith(QLatin1String(".mkv")));
    const bool isAudio = !isVideo && (kind == QLatin1String("voice") || kind == QLatin1String("audio")
        || fileMime.startsWith(QLatin1String("audio/"))
        || lowerName.endsWith(QLatin1String(".ogg")) || lowerName.endsWith(QLatin1String(".opus"))
        || lowerName.endsWith(QLatin1String(".m4a")) || lowerName.endsWith(QLatin1String(".mp3"))
        || lowerName.endsWith(QLatin1String(".wav")) || lowerName.endsWith(QLatin1String(".aac"))
        || lowerPath.endsWith(QLatin1String(".ogg")) || lowerPath.endsWith(QLatin1String(".opus"))
        || lowerPath.endsWith(QLatin1String(".m4a")) || lowerPath.endsWith(QLatin1String(".mp3"))
        || lowerPath.endsWith(QLatin1String(".wav")) || lowerPath.endsWith(QLatin1String(".aac")));
    const bool hasLink = !linkTitle.isEmpty() || !linkUrl.isEmpty();

    if (kind == QLatin1String("sticker")) {
        return QString::fromLatin1("[Sticker]");
    }
    if (isGif) {
        return text.isEmpty() ? QString::fromLatin1("[GIF]") : (QString::fromLatin1("[GIF] ") + text);
    }
    if (isVideo) {
        return text.isEmpty() ? QString::fromLatin1("[Video]") : (QString::fromLatin1("[Video] ") + text);
    }
    if (isAudio) {
        if (kind == QLatin1String("voice") || fileName.isEmpty() || lowerName.startsWith(QLatin1String("voice"))) {
            return QString::fromLatin1("[Voice message]");
        }
        return QString::fromLatin1("[Audio] ") + fileName;
    }
    if (kind == QLatin1String("image") || (hasImg && !hasLink)) {
        return text.isEmpty() ? QString::fromLatin1("[Photo]") : (QString::fromLatin1("[Photo] ") + text);
    }
    if (kind == QLatin1String("file") || hasFile) {
        if (!fileName.isEmpty()) {
            return QString::fromLatin1("[File] ") + fileName;
        }
        return text.isEmpty() ? QString::fromLatin1("[File]") : (QString::fromLatin1("[File] ") + text);
    }
    if (kind == QLatin1String("location")) {
        return text.isEmpty() ? QString::fromLatin1("[Location]") : text;
    }
    if (kind == QLatin1String("poll")) {
        return text.isEmpty() ? QString::fromLatin1("[Poll]") : (QString::fromLatin1("[Poll] ") + text);
    }
    if (hasLink) {
        const QString lowerUrl = linkUrl.toLower();
        const bool isReel = lowerUrl.contains(QLatin1String("/reel/"))
            || lowerUrl.contains(QLatin1String("/reels/"))
            || lowerUrl.contains(QLatin1String("fb.watch"));
        const QString tag = isReel ? QString::fromLatin1("[Reel]") : QString::fromLatin1("[Link]");
        if (!linkTitle.isEmpty()) {
            return tag + QLatin1Char(' ') + linkTitle;
        }
        if (!text.isEmpty() && text != linkUrl) {
            return tag + QLatin1Char(' ') + text;
        }
        return tag;
    }
    return text.isEmpty() ? QString::fromLatin1("New message") : text;
}
