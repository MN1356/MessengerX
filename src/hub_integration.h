#ifndef HUB_INTEGRATION_H
#define HUB_INTEGRATION_H

#include <QMap>
#include <QObject>
#include <QString>
#include <QVariantMap>

class HubIntegration : public QObject
{
    Q_OBJECT
public:
    explicit HubIntegration(QObject *parent = 0);
    virtual ~HubIntegration();

    bool init();
    bool isReady() const;

    bool upsertThreadItem(const QString &threadId,
                          const QString &title,
                          const QString &preview,
                          qint64 timestampMs,
                          bool notify);
    void markThreadRead(const QString &threadId);
    void syncThreadRead(const QString &threadId, qint64 upToTimestampMs);
    void markThreadUnread(const QString &threadId);
    void noteOutgoing(const QString &threadId,
                      const QString &preview,
                      qint64 timestampMs);
    void removeThreadItem(const QString &threadId);
    void clearAllItems();
    void updateThreadTitle(const QString &threadId, const QString &title);

    static const char *ACTION_OPEN;
    static const char *ACTION_MARK_READ;
    static const char *ACTION_MARK_UNREAD;
    static const char *ACTION_DELETE;

    static bool isPlaceholderTitle(const QString &title);
    static QString formatNotificationBody(const QVariantMap &msg);
    static QString publicAssetPath();
    static void ensureNotificationDefaults();

private:
    Q_DISABLE_COPY(HubIntegration)

    struct ThreadItemState {
        QString title;
        QString preview;
        qint64 timestampMs;
        int outState;
        int unread;
        int total;
        ThreadItemState() : timestampMs(0), outState(-1), unread(0), total(0) {}
    };

    bool initInternal(bool forceRegister);
    void dropConnection();
    void setAccountUnread(bool unread);
    bool anyUnread() const;
    bool ensureState(const QString &threadId);
    void saveState(const QString &threadId);
    void forgetState(const QString &threadId);
    int submitInboxItemRaw(const QString &threadId, const ThreadItemState &st, bool notify, bool allowAdd);
    bool submitInboxItem(const QString &threadId, const ThreadItemState &st, bool notify, bool allowAdd);
    bool publishState(const QString &threadId, bool notify, bool allowAdd);

    QMap<QString, ThreadItemState> m_items;
    void *m_udsHandle;
    bool m_ready;
    bool m_accountUnread;
    bool m_initAttempted;
    qint64 m_lastInitAttemptMs;

    // Do NOT change ACCOUNT_ID: changing it on BB10 OS 10.3.x leaves permanent ghost Hub accounts.
    static const long long ACCOUNT_ID = 525252002LL;
};

#endif
