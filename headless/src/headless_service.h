#ifndef HEADLESS_SERVICE_H
#define HEADLESS_SERVICE_H

#include "hub_integration.h"

#include <bb/platform/NotificationDialog>
#include <bb/platform/NotificationResult>
#include <bb/system/InvokeManager>
#include <bb/system/InvokeRequest>
#include <bb/system/SystemUiButton>
#include <QMap>
#include <QNetworkAccessManager>
#include <QNetworkConfiguration>
#include <QNetworkConfigurationManager>
#include <QNetworkReply>
#include <QObject>
#include <QProcess>
#include <QString>
#include <QTimer>
#include <QVariant>

class HeadlessService : public QObject
{
    Q_OBJECT

public:
    explicit HeadlessService(QObject *parent = 0);
    virtual ~HeadlessService();

public Q_SLOTS:
    void shutdown();

private Q_SLOTS:
    void probeHealth();
    void onHealthFinished();
    void pollEvents();
    void onEventsFinished();
    void restartDaemonLater();
    void onDaemonOutput();
    void onDaemonError(QProcess::ProcessError err);
    void onDaemonFinished(int exitCode, QProcess::ExitStatus exitStatus);
    void onInvoked(const bb::system::InvokeRequest &req);
    void onIncomingCallDialogFinished(bb::platform::NotificationResult::Type result);
    void onNetworkChanged();
    void sendNetworkReconnect();

private:
    void startDaemon();
    bool isUiForeground() const;
    void postMessageNotification(const QString &threadId, const QVariantMap &msg);
    void showIncomingCallDialog(const QString &callerName, const QString &callType);
    void dismissIncomingCallDialog();
    QVariant parseJsonReply(QNetworkReply *reply, QString *errorOut) const;
    QNetworkReply *getRequest(const QString &path);
    QNetworkReply *postJson(const QString &path, const QVariantMap &payload);

    QProcess *m_daemon;
    QNetworkAccessManager *m_nam;
    QNetworkConfigurationManager *m_netConfig;
    QTimer *m_healthTimer;
    QTimer *m_restartTimer;
    QTimer *m_netReconnectTimer;
    QNetworkReply *m_eventsReply;
    HubIntegration *m_hub;
    bb::system::InvokeManager *m_invoke;
    bb::platform::NotificationDialog *m_callNotifDialog;
    bb::system::SystemUiButton *m_callNotifAcceptBtn;
    bb::system::SystemUiButton *m_callNotifDeclineBtn;

    bool m_shuttingDown;
    bool m_daemonReady;
    bool m_polling;
    bool m_primed;
    bool m_ringing;
    qulonglong m_sinceSeq;
    QString m_baseUrl;
    QString m_daemonExePath;
    QString m_ringingConference;
    QMap<QString, QString> m_threadNames;
};

#endif
