#include <bb/cascades/AbstractPane>
#include <bb/cascades/Application>
#include <bb/cascades/QmlDocument>
#include <QDateTime>
#include <QDeclarativeContext>
#include <QDeclarativeEngine>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QMutex>
#include <QMutexLocker>
#include <QTextCodec>
#include <QTimer>
#include <QtDeclarative>
#include <cstdio>

#include "backend.h"
#include "gif_animator.h"
#include "memory_patch.h"

using namespace bb::cascades;

static const char *kSharedLogDir = "/accounts/1000/shared/documents";
static const char *kSharedLogPath = "/accounts/1000/shared/documents/MessengerX.log";

static QFile *g_logFile = 0;
static QMutex *g_logMutex = 0;

static void msgHandler(QtMsgType type, const char *msg)
{
    const char *tag = "D";
    if (type == QtWarningMsg) {
        tag = "W";
    } else if (type == QtCriticalMsg) {
        tag = "C";
    } else if (type == QtFatalMsg) {
        tag = "F";
    }
    const QByteArray line = QString("[%1] [UI/%2] %3\n")
                                .arg(QDateTime::currentDateTime().toString("HH:mm:ss.zzz"))
                                .arg(tag)
                                .arg(QString::fromUtf8(msg ? msg : ""))
                                .toUtf8();
    if (g_logMutex) {
        QMutexLocker lock(g_logMutex);
        if (g_logFile && g_logFile->isOpen()) {
            g_logFile->write(line);
            g_logFile->flush();
        }
    }
    std::fprintf(stderr, "[%s] %s\n", tag, msg);
}

static bool loaded(QmlDocument *document, const char *name)
{
    if (!document->hasErrors()) {
        return true;
    }
    QDir().mkpath(kSharedLogDir);
    QFile log(kSharedLogPath);
    if (!log.open(QIODevice::WriteOnly | QIODevice::Append)) {
        log.setFileName(QDir::homePath() + "/messenger10-qml-errors.log");
        log.open(QIODevice::WriteOnly | QIODevice::Append);
    }
    if (log.isOpen()) {
        foreach (const QDeclarativeError &error, document->errors()) {
            log.write(QString("[%1] [QML] %2: %3\n")
                          .arg(QDateTime::currentDateTime().toString("HH:mm:ss.zzz"), name, error.toString())
                          .toUtf8());
        }
        log.flush();
    }
    return false;
}

Q_DECL_EXPORT int main(int argc, char **argv)
{
    Application app(argc, argv);
    QTextCodec::setCodecForTr(QTextCodec::codecForName("UTF-8"));
    QTextCodec::setCodecForCStrings(QTextCodec::codecForName("UTF-8"));

    QMutex logMutex;
    QDir().mkpath(kSharedLogDir);
    QFile logFile(kSharedLogPath);
    const QFileInfo sharedInfo(kSharedLogPath);
    QIODevice::OpenMode openMode = QIODevice::WriteOnly;
    openMode |= (sharedInfo.exists() && sharedInfo.size() > 2 * 1024 * 1024)
        ? QIODevice::Truncate
        : QIODevice::Append;
    if (!logFile.open(openMode)) {
        logFile.setFileName(QDir::homePath() + "/messenger10.log");
        logFile.open(QIODevice::WriteOnly | QIODevice::Append);
    }
    if (logFile.isOpen()) {
        logFile.write(QString("\n===== MessengerX UI started %1 =====\n")
                          .arg(QDateTime::currentDateTime().toString("yyyy-MM-dd HH:mm:ss"))
                          .toUtf8());
        logFile.flush();
        g_logMutex = &logMutex;
        g_logFile = &logFile;
        qInstallMsgHandler(msgHandler);
    }

    Backend backend(&app);
    QObject::connect(&app, SIGNAL(aboutToQuit()), &backend, SLOT(shutdown()));
    MemoryPatch memoryPatch(&app);

    QmlDocument::defaultDeclarativeEngine()->rootContext()->setContextProperty("backend", &backend);
    QmlDocument::defaultDeclarativeEngine()->rootContext()->setContextProperty("memoryPatch", &memoryPatch);
    qmlRegisterType<GifAnimator>("Messenger", 1, 0, "GifAnimator");
    qmlRegisterType<QTimer>("Messenger", 1, 0, "QTimer");

    QmlDocument *document = QmlDocument::create("asset:///main.qml").parent(&app);
    if (!loaded(document, "main.qml")) {
        qInstallMsgHandler(0);
        g_logFile = 0;
        g_logMutex = 0;
        return 1;
    }
    AbstractPane *root = document->createRootObject<AbstractPane>();
    if (!root) {
        qInstallMsgHandler(0);
        g_logFile = 0;
        g_logMutex = 0;
        return 1;
    }
    app.setScene(root);
    int rc = Application::exec();
    qInstallMsgHandler(0);
    g_logFile = 0;
    g_logMutex = 0;
    return rc;
}
