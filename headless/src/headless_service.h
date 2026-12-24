#ifndef HEADLESS_SERVICE_H
#define HEADLESS_SERVICE_H

#include "call_audio.h"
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
    void onRingVibrateTick();
    void onHmemWatchTick();
    void onLockCallActionPoll();
    void onLauncherStartFinished(int exitCode, QProcess::ExitStatus exitStatus);

private:
    void startDaemon();
    bool isUiForeground() const;
    bool isUiAlive() const;
    bool isDeviceUnlocked() const;
    void bringUiToForegroundForVideo();
    void postMessageNotification(const QString &threadId, const QVariantMap &msg);
    void showIncomingCallDialog(const QString &callerName, const QString &callType);
    void showActiveLockCallDialog(const QString &callerName);
    void dismissIncomingCallDialog();
    bool hasRootLockOverlay() const;
    void writeLockCallState(const QString &state, const QString &callerName, const QString &callType);
    void launchLockCallOverlay(const QString &callerName, const QString &callType, const QString &avatarPath);
    void stopLockCallOverlay(const QString &finalState);
    QVariant parseJsonReply(QNetworkReply *reply, QString *errorOut) const;
    QNetworkReply *getRequest(const QString &path);
    QNetworkReply *postJson(const QString &path, const QVariantMap &payload);

    QProcess *m_daemon;
    QNetworkAccessManager *m_nam;
    QNetworkConfigurationManager *m_netConfig;
    QTimer *m_healthTimer;
    QTimer *m_restartTimer;
    QTimer *m_netReconnectTimer;
    QTimer *m_ringVibrateTimer;
    QTimer *m_hmemWatchTimer;
    QTimer *m_lockCallPollTimer;
    QNetworkReply *m_eventsReply;
    HubIntegration *m_hub;
    CallAudioPlayer *m_callAudio;
    bb::system::InvokeManager *m_invoke;
    bb::platform::NotificationDialog *m_callNotifDialog;
    bb::system::SystemUiButton *m_callNotifAcceptBtn;
    bb::system::SystemUiButton *m_callNotifDeclineBtn;

    bool m_shuttingDown;
    bool m_daemonReady;
    bool m_polling;
    bool m_primed;
    bool m_ringing;
    bool m_inLockCallDialog;
    bool m_lockOverlayActive;
    bool m_pendingVideoOpen;
    bool m_lockMuted;
    bool m_lockSpeaker;
    qint64 m_lockConnectedTs;
    bool m_healthInFlight;
    int m_restartBackoffMs;
    int m_videoUnlockTicks;
    int m_videoLaunchRetries;
    int m_capMiB;
    int m_hmemTicks;
    int m_hmemRootSeenTicks;
    qulonglong m_sinceSeq;
    QString m_baseUrl;
    QString m_daemonExePath;
    QString m_ringingConference;
    QString m_ringingCallerName;
    QString m_ringingCallType;
    QString m_ringingAvatarPath;
    QMap<QString, QString> m_threadNames;
};

#endif
