#ifndef CALL_VIDEO_H
#define CALL_VIDEO_H

#include <QByteArray>
#include <QMutex>
#include <QString>
#include <QThread>

class CameraTxWorker;

// Shared process-wide synchronization for libq10video.so loading and open/close.
QMutex *q10VideoLibraryMutex();
void *q10VideoLibraryHandle();

// CallVideoPlayer handles remote H.264 RX (/call/video/rx via libq10video.so) and
// manages a dedicated CameraTxWorker thread for hardware camera H.264 TX (/call/video/tx).
class CallVideoPlayer : public QThread
{
    Q_OBJECT
public:
    explicit CallVideoPlayer(QObject *parent = 0);
    ~CallVideoPlayer();

    void startPreview();
    void startVideo(const QString &host, int port);
    void stopVideo();
    void switchCamera();
    void setCameraEnabled(bool enabled);
    void setDisplayActive(bool active);

    bool takeLatestFrame(QByteArray &outRgbx, int &outW, int &outH);
    bool takeLatestLocalFrame(QByteArray &outRgbx, int &outW, int &outH);

    // Internal hook called by CameraTxWorker.
    void postLocalFrame(const QByteArray &rgbx, int w, int h);

signals:
    void frameReady();
    void localFrameReady();

protected:
    void run();

private:
    QMutex m_mu;
    QString m_host;
    int m_port;
    int m_sockFd;
    volatile bool m_stop;
    volatile bool m_displayActive;
    volatile bool m_waitForKey;

    QMutex m_frameMu;
    QByteArray m_latestRgbx;
    int m_latestW;
    int m_latestH;
    bool m_framePending;

    QMutex m_localMu;
    QByteArray m_localRgbx;
    int m_localW;
    int m_localH;
    bool m_localPending;

    CameraTxWorker *m_txWorker;
};

#endif
