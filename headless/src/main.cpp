#include "headless_service.h"

#include <bb/Application>

#include <QByteArray>
#include <QDateTime>
#include <QDebug>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QTextCodec>

#include <cstring>
#include <fcntl.h>
#include <signal.h>
#include <sys/resource.h>
#include <unistd.h>

static const char *kSharedLogDir = "/accounts/1000/shared/documents";
static const char *kSharedLogPath = "/accounts/1000/shared/documents/MessengerX.log";

static QFile *g_logFile = 0;
static QFile *g_sharedLogFile = 0;

static void headlessMessageHandler(QtMsgType type, const char *msg)
{
    if (!g_logFile) {
        const QString path = QDir::homePath() + "/headless.log";
        g_logFile = new QFile(path);
        const QFileInfo fi(path);
        QIODevice::OpenMode mode = QIODevice::WriteOnly | QIODevice::Text;
        mode |= (fi.exists() && fi.size() > 1024 * 1024) ? QIODevice::Truncate : QIODevice::Append;
        if (g_logFile->open(mode)) {
            g_logFile->write(QString("\n===== MessengerX Headless started %1 =====\n")
                                 .arg(QDateTime::currentDateTime().toString("yyyy-MM-dd HH:mm:ss"))
                                 .toUtf8());
            g_logFile->flush();
        }
    }
    if (!g_sharedLogFile) {
        QDir().mkpath(kSharedLogDir);
        g_sharedLogFile = new QFile(kSharedLogPath);
        const QFileInfo sfi(kSharedLogPath);
        QIODevice::OpenMode smode = QIODevice::WriteOnly | QIODevice::Text;
        smode |= (sfi.exists() && sfi.size() > 2 * 1024 * 1024) ? QIODevice::Truncate : QIODevice::Append;
        if (g_sharedLogFile->open(smode)) {
            g_sharedLogFile->write(QString("\n===== MessengerX Headless started %1 =====\n")
                                       .arg(QDateTime::currentDateTime().toString("yyyy-MM-dd HH:mm:ss"))
                                       .toUtf8());
            g_sharedLogFile->flush();
        }
    }
    const char *lvl = (type == QtWarningMsg)  ? "WARN"
                    : (type == QtCriticalMsg) ? "ERROR"
                    : (type == QtFatalMsg)    ? "FATAL"
                                              : "DEBUG";
    const QString ts = QDateTime::currentDateTime().toString("HH:mm:ss.zzz");
    const QString text = QString::fromUtf8(msg ? msg : "");
    if (g_logFile && g_logFile->isOpen()) {
        g_logFile->write(QString("[%1] [%2] %3\n").arg(ts, lvl, text).toUtf8());
        g_logFile->flush();
    }
    if (g_sharedLogFile && g_sharedLogFile->isOpen()) {
        g_sharedLogFile->write(QString("[%1] [HL/%2] %3\n").arg(ts, lvl, text).toUtf8());
        g_sharedLogFile->flush();
    }
    if (type == QtFatalMsg) {
        abort();
    }
}

// Hold the lock fd for the lifetime of the process so QNX releases it automatically on exit.
static int g_lockFd = -1;

static bool acquireSingleInstanceLock()
{
    const QByteArray path = (QDir::homePath() + "/headless.lock").toLocal8Bit();
    int fd = ::open(path.constData(), O_RDWR | O_CREAT, 0600);
    if (fd < 0) {
        return true;
    }
    struct flock fl;
    std::memset(&fl, 0, sizeof(fl));
    fl.l_type = F_WRLCK;
    fl.l_whence = SEEK_SET;
    fl.l_start = 0;
    fl.l_len = 0;
    if (::fcntl(fd, F_SETLK, &fl) == -1) {
        ::close(fd);
        return false;
    }
    g_lockFd = fd;
    return true;
}

Q_DECL_EXPORT int main(int argc, char **argv)
{
    ::signal(SIGPIPE, SIG_IGN);
    qInstallMsgHandler(headlessMessageHandler);

    QTextCodec::setCodecForCStrings(QTextCodec::codecForName("UTF-8"));
    QTextCodec::setCodecForTr(QTextCodec::codecForName("UTF-8"));

    if (!acquireSingleInstanceLock()) {
        qDebug() << "Another Messenger10Headless instance is already running; exiting";
        return 0;
    }

    struct rlimit rl;
    if (::getrlimit(RLIMIT_DATA, &rl) == 0) {
        qDebug() << "RLIMIT_DATA soft=" << (qulonglong)rl.rlim_cur
                 << "hard=" << (qulonglong)rl.rlim_max;
    }

    // Must construct bb::Application (not QCoreApplication) so BPS/Navigator handshake completes within 6s.
    bb::Application app(argc, argv);
    HeadlessService service(&app);
    QObject::connect(&app, SIGNAL(aboutToQuit()), &service, SLOT(shutdown()));

    return app.exec();
}
