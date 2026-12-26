#ifndef CALL_AUDIO_H
#define CALL_AUDIO_H

#include <QByteArray>
#include <QMutex>
#include <QQueue>
#include <QString>
#include <QStringList>
#include <QThread>

class CallAudioPlayer : public QThread
{
    Q_OBJECT
public:
    explicit CallAudioPlayer(QObject *parent = 0);
    ~CallAudioPlayer();

    void startPlayback(const QString &host, int port);
    void startTone(bool incoming);
    void stopPlayback();
    bool isCallAudioRunning() const;

    enum AudioRoute {
        RouteAuto = 0,
        RouteHandset = 1,
        RouteSpeaker = 2,
        RouteHeadset = 3,
        RouteBluetooth = 4
    };

    void setMuted(bool muted);
    void setSpeaker(bool speaker);
    void setAudioRoute(int route);
    void setPassportHeadroom(bool isPassport);

    static QStringList availableRoutes();
    static QString effectiveRouteName(int requestedRoute);

protected:
    void run();

private:
    class RxReader : public QThread
    {
    public:
        explicit RxReader(CallAudioPlayer *owner) : m_owner(owner) {}
    protected:
        void run() { m_owner->rxLoop(); }
    private:
        CallAudioPlayer *m_owner;
    };

    void rxLoop();
    void toneLoop();

    enum Mode {
        ModeIdle = 0,
        ModeCall = 1,
        ModeRingtone = 2,
        ModeRingback = 3
    };

    QMutex m_mu;
    QString m_host;
    int m_port;
    int m_sockFd;
    int m_txSockFd;
    RxReader *m_rxReader;
    QMutex m_rxMu;
    QQueue<QByteArray> m_rxQueue;
    volatile bool m_rxEof;
    volatile bool m_stop;
    volatile bool m_muted;
    volatile int m_audioRoute;
    volatile bool m_reopenRequested;
    volatile bool m_isPassport;
    volatile int m_mode;
};

#endif
