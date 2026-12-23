#include "memory_patch.h"

#include <QDir>
#include <QFile>
#include <QProcessEnvironment>
#include <QSettings>
#include <QStringList>

#include <fcntl.h>
#include <unistd.h>

static const char *kResultFile = "/accounts/1000/shared/documents/messenger10-memory-patch.txt";
static const char *kAddonStart = "/var/addons/headless-mem/init/start.sh";
static const char *kMarker = "Installation completed successfully.";

static bool detectInstalled()
{
    if (QFile::exists(kAddonStart)) {
        return true;
    }
    if (QSettings().value("memoryPatch/installed", false).toBool()) {
        return true;
    }
    QFile resFile(kResultFile);
    if (resFile.open(QIODevice::ReadOnly)) {
        const QByteArray raw = resFile.readAll();
        resFile.close();
        if (QString::fromUtf8(raw).contains(kMarker)) {
            QSettings().setValue("memoryPatch/installed", true);
            return true;
        }
    }
    return false;
}

static int readHeadlessLimitMiB()
{
    QFile rf(QDir::homePath() + "/headless_rlimit_mib.txt");
    if (rf.open(QIODevice::ReadOnly)) {
        bool ok = false;
        const int v = QString::fromUtf8(rf.readAll()).trimmed().toInt(&ok);
        rf.close();
        if (ok && v > 0) {
            return v;
        }
    }
    return 0;
}

MemoryPatch::MemoryPatch(QObject *parent)
    : QObject(parent)
    , m_installed(detectInstalled())
    , m_headlessLimitMiB(readHeadlessLimitMiB())
    , m_busy(false)
    , m_closingAll(false)
{
    if (QFile::exists("/base/bin/__root")) {
        m_helper = "/base/bin/__root";
    } else if (QFile::exists("/base/bin/u_root")) {
        m_helper = "/base/bin/u_root";
    } else {
        m_headline = tr("Root access via AutoRoot v4 is required.");
    }

    m_process.setProcessChannelMode(QProcess::MergedChannels);
    connect(&m_process, SIGNAL(finished(int, QProcess::ExitStatus)),
            this, SLOT(processFinished(int, QProcess::ExitStatus)));
    connect(&m_process, SIGNAL(error(QProcess::ProcessError)),
            this, SLOT(processError(QProcess::ProcessError)));
}

void MemoryPatch::refreshStatus()
{
    const bool inst = detectInstalled();
    const int lim = readHeadlessLimitMiB();
    if (inst != m_installed || lim != m_headlessLimitMiB) {
        m_installed = inst;
        m_headlessLimitMiB = lim;
        emit changed();
    }
}

void MemoryPatch::fail(const QString &headline)
{
    m_headline = headline;
    emit changed();
    emit finished(false);
}

void MemoryPatch::install()
{
    if (m_busy) {
        return;
    }
    if (m_helper.isEmpty()) {
        fail(m_headline);
        return;
    }
    const QString zip = QDir::currentPath() + "/app/native/headless-mem.zip";
    if (!QFile::exists(zip)) {
        fail(tr("Patch package missing from app."));
        return;
    }
    m_closingAll = false;
    runRoot("L=/var/log/installer.log; n0=$(grep -c HMEM $L 2>/dev/null); "
            "/var/rootdata/installer \"$M10_ZIP\" </dev/null; "
            "i=0; while [ $i -lt 20 ] && [ \"$(grep -c HMEM $L 2>/dev/null)\" = \"${n0:-0}\" ]; do sleep 1; i=$((i+1)); done; "
            "grep HMEM $L 2>/dev/null; true",
            zip);
}

void MemoryPatch::closeAll()
{
    if (m_busy || m_helper.isEmpty()) {
        return;
    }
    m_closingAll = true;
    runRoot("sleep 1; slay -f messenger-daemon 2>/dev/null; slay -f Messenger10Headless 2>/dev/null; slay -f messenger10 2>/dev/null; true",
            QString());
}

void MemoryPatch::runRoot(const QString &commands, const QString &zip)
{
    const QString patcher = QDir::currentPath() + "/app/native/m10-install-patcher";
    if (!QFile::exists(patcher)) {
        fail(tr("Patch installer missing from app."));
        return;
    }

    QProcessEnvironment env;
    env.insert("PATH", "/proc/boot:/bin:/usr/bin:/sbin:/usr/sbin:/base/bin");
    env.insert("HOME", "/root");
    env.insert("M10_ZIP", zip);
    env.insert("M10_CMD", commands);
    env.insert("M10_PATCHER", patcher);
    m_process.setProcessEnvironment(env);

    m_headline.clear();
    m_busy = true;
    emit changed();

    for (long fd = 3, max = sysconf(_SC_OPEN_MAX); fd < max; ++fd) {
        fcntl((int)fd, F_SETFD, FD_CLOEXEC);
    }

    m_process.start(m_helper, QStringList());
    if (!m_busy) {
        return;
    }
    m_process.write(
        "cd /\n"
        "umask 077\n"
        "D=$(mktemp -d /var/tmp/m10-patch.XXXXXX 2>/dev/null)\n"
        "if [ -z \"$D\" ] || [ ! -d \"$D\" ]; then\n"
        "D=/var/rootdata/.m10-patch.$$\n"
        "rm -rf \"$D\" && mkdir -m 700 \"$D\" || exit 1\n"
        "fi\n"
        "export M10_OUT=\"$D/out\"\n"
        "H=\"$D/m10-install-patcher\"\n"
        "cp \"$M10_PATCHER\" \"$H\" && chmod 700 \"$H\" && /proc/boot/pathtrust \"!$H\" >/dev/null 2>&1\n"
        "if ! \"$H\" sh -c 'sh -c \"$M10_CMD\" </dev/null >\"$M10_OUT\" 2>&1; "
        "mv \"$M10_OUT\" \"$M10_OUT.done\"' </dev/null >/dev/null 2>&1; then\n"
        "echo \"Could not start commands via m10-install-patcher.\"\n"
        "rm -rf \"$D\"\n"
        "exit\n"
        "fi\n"
        "rm -f \"$H\"\n"
        "while [ ! -f \"$M10_OUT.done\" ]; do sleep 1; done\n"
        "cat \"$M10_OUT.done\"\n"
        "rm -rf \"$D\"\n");
    m_process.closeWriteChannel();
}

void MemoryPatch::processFinished(int exitCode, QProcess::ExitStatus status)
{
    Q_UNUSED(exitCode);
    Q_UNUSED(status);
    if (!m_busy) {
        return;
    }

    const QByteArray data = m_process.readAll();
    if (m_closingAll) {
        m_closingAll = false;
        m_busy = false;
        emit changed();
        return;
    }

    const QString text = QString::fromUtf8(data);
    const bool ok = text.contains(kMarker) || QFile::exists(kAddonStart);

    QFile file(kResultFile);
    if (file.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        file.write(data);
        file.close();
    }

    if (ok) {
        QSettings().setValue("memoryPatch/installed", true);
        m_headline.clear();
        m_installed = true;
    } else {
        if (text.trimmed().isEmpty()) {
            m_headline = tr("Root permission check failed.");
        } else {
            m_headline = tr("Installation did not complete. Details saved to Documents.");
        }
        m_installed = detectInstalled();
    }

    m_busy = false;
    emit changed();
    emit finished(ok);
}

void MemoryPatch::processError(QProcess::ProcessError error)
{
    if (error != QProcess::FailedToStart || !m_busy) {
        return;
    }
    m_closingAll = false;
    m_busy = false;
    fail(tr("Could not run root installer."));
}
