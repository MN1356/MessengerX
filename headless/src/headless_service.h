#ifndef HEADLESS_SERVICE_H
#define HEADLESS_SERVICE_H

#include "call_audio.h"
#include "hub_integration.h"

#include <bb/platform/DeviceLockState>
#include <bb/platform/HomeScreen>
#include <bb/platform/NotificationApplicationSettings>
#include <bb/platform/NotificationDialog>
#include <bb/platform/NotificationGlobalSettings>
#include <bb/platform/NotificationMode>
#include <bb/platform/NotificationPolicy>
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
    void onNotificationClaimFinished();
    void restartDaemonLater();
    void onDaemonOutput();
    void onDaemonError(QProcess::ProcessError err);
    void onDaemonFinished(int exitCode, QProcess::ExitStatus exitStatus);
    void onInvoked(const bb::system::InvokeRequest &req);
    void onIncomingCallDialogFinished(bb::platform::NotificationResult::Type result);
    void onNetworkChanged();
    void onNetworkConfigChanged(const QNetworkConfiguration &cfg);
    void sendNetworkReconnect();
    void onRingVibrateTick();
    void onHmemWatchTick();
    void onLockCallActionPoll();
    void onLedWatchTick();
    void onCallLedTick();
    void onNotifDeliverTick();
    void onDeviceLockStateChanged(bb::platform::DeviceLockState::Type newState);
    void onNotificationProfileChanged();
    void onWakeProcessStarted();
    void onWakeProcessError(QProcess::ProcessError err);
    void onLauncherStartStarted();
    void onLauncherStartError(QProcess::ProcessError err);
    void onLauncherStartFinished(int exitCode, QProcess::ExitStatus exitStatus);
    void onLockOverlayStarted();
    void onLockOverlayError(QProcess::ProcessError err);
    void onLockOverlayFinished(int exitCode, QProcess::ExitStatus exitStatus);

private:
    void startDaemon();
    bool isUiForeground() const;
    bool isUiAlive() const;
    bool isDeviceUnlocked() const;
    bool isDisplayOff() const;
    void bringUiToForegroundForVideo();
    void triggerMessageLed(const QString &threadId = QString());
    void clearMessageLed();
    void triggerCallLed();
    void clearCallLed();
    bool wakeScreenForNotification();
    struct PendingMessageNotif {
        QString threadId;
        QString title;
        QString body;
        qint64 ts;
        qulonglong traceSeq;
        qint64 queuedMs;
        qint64 litMs;
    };
    void deliverMessageNotification(const QString &threadId, const QString &title, const QString &body, qint64 ts, qulonglong traceSeq);
    void postMessageNotification(const QString &threadId, const QVariantMap &msg, qulonglong traceSeq);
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
    QTimer *m_ledWatchTimer;
    QTimer *m_callLedTimer;
    QTimer *m_notifDeliverTimer;
    QList<PendingMessageNotif> m_pendingNotifs;
    QNetworkReply *m_eventsReply;
    HubIntegration *m_hub;
    CallAudioPlayer *m_callAudio;
    bb::system::InvokeManager *m_invoke;
    bb::platform::HomeScreen *m_homeScreen;
    bb::platform::NotificationGlobalSettings *m_notifGlobalSettings;
    bb::platform::NotificationApplicationSettings *m_notifAppSettings;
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
    bool m_msgLedActive;
    bool m_callLedActive;
    qint64 m_msgLedLastBurstMs;
    qint64 m_lockConnectedTs;
    bool m_healthInFlight;
    int m_restartBackoffMs;
    int m_videoUnlockTicks;
    int m_videoLaunchRetries;
    int m_capMiB;
    int m_hmemTicks;
    int m_hmemRootSeenTicks;
    int m_msgLedCycles;
    qulonglong m_sinceSeq;
    QString m_eventStreamId;
    QString m_baseUrl;
    QString m_lastActiveNetId;
    QString m_daemonExePath;
    QString m_ringingConference;
    QString m_ringingCallerName;
    QString m_ringingCallType;
    QString m_ringingAvatarPath;
    QString m_msgLedThreadId;
    QMap<QString, QString> m_threadNames;
};

#endif
