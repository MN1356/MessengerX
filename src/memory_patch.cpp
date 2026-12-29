#include "memory_patch.h"

#include <QCoreApplication>
#include <QDateTime>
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

static QString availableRootHelper()
{
    if (QFile::exists("/base/bin/__root"))
        return QLatin1String("/base/bin/__root");
    if (QFile::exists("/base/bin/u_root"))
        return QLatin1String("/base/bin/u_root");
    return QString();
}

static void recordPatchResult(int exitCode, bool normalExit, bool markerSeen, bool addonVisible, int limitMiB)
{
    QFile file(QDir::homePath() + "/memory_patch_status.txt");
    if (!file.open(QIODevice::WriteOnly | QIODevice::Truncate | QIODevice::Text))
        return;
    file.setPermissions(QFile::ReadOwner | QFile::WriteOwner);
    const QString record = QString("recorded_at=%1\nnormal_exit=%2\nexit_code=%3\n"
                                   "success_marker_seen=%4\naddon_visible=%5\nheadless_limit_mib=%6\n")
        .arg(QDateTime::currentDateTime().toString(Qt::ISODate))
        .arg(int(normalExit)).arg(exitCode).arg(int(markerSeen)).arg(int(addonVisible)).arg(limitMiB);
    file.write(record.toUtf8());
}

MemoryPatch::MemoryPatch(QObject *parent)
    : QObject(parent)
    , m_helper(availableRootHelper())
    , m_installed(detectInstalled())
    , m_headlessLimitMiB(readHeadlessLimitMiB())
    , m_busy(false)
{
    m_process.setProcessChannelMode(QProcess::MergedChannels);
    connect(&m_process, SIGNAL(finished(int, QProcess::ExitStatus)),
            this, SLOT(processFinished(int, QProcess::ExitStatus)));
    connect(&m_process, SIGNAL(error(QProcess::ProcessError)),
            this, SLOT(processError(QProcess::ProcessError)));
}

void MemoryPatch::refreshStatus()
{
    const QString helper = m_busy ? m_helper : availableRootHelper();
    const bool inst = m_busy ? m_installed : detectInstalled();
    const int lim = readHeadlessLimitMiB();
    if (inst != m_installed || lim != m_headlessLimitMiB || helper != m_helper) {
        m_helper = helper;
        m_installed = inst;
        m_headlessLimitMiB = lim;
        emit changed();
    }
}

void MemoryPatch::fail(const QString &errorKey)
{
    m_errorKey = errorKey;
    emit changed();
    emit finished(false);
}

void MemoryPatch::install()
{
    if (m_busy) {
        return;
    }
    refreshStatus();
    if (m_installed || active()) {
        return;
    }
    if (m_helper.isEmpty()) {
        return;
    }
    const QString zip = QDir::currentPath() + "/app/native/headless-mem.zip";
    if (!QFile::exists(zip)) {
        fail(QLatin1String("headlessPatchMissing"));
        return;
    }
    runRoot("L=/var/log/installer.log; n0=$(grep -c HMEM $L 2>/dev/null); "
            "/var/rootdata/installer \"$M10_ZIP\" </dev/null; "
            "i=0; while [ $i -lt 20 ] && [ \"$(grep -c HMEM $L 2>/dev/null)\" = \"${n0:-0}\" ]; do sleep 1; i=$((i+1)); done; "
            "grep HMEM $L 2>/dev/null; true",
            zip);
}

void MemoryPatch::closeApp()
{
    if (!m_busy)
        QCoreApplication::quit();
}

void MemoryPatch::runRoot(const QString &commands, const QString &zip)
{
    const QString patcher = QDir::currentPath() + "/app/native/m10-install-patcher";
    if (!QFile::exists(patcher)) {
        fail(QLatin1String("headlessPatchMissing"));
        return;
    }

    QProcessEnvironment env;
    env.insert("PATH", "/proc/boot:/bin:/usr/bin:/sbin:/usr/sbin:/base/bin");
    env.insert("HOME", "/root");
    env.insert("M10_ZIP", zip);
    env.insert("M10_CMD", commands);
    env.insert("M10_PATCHER", patcher);
    m_process.setProcessEnvironment(env);

    m_errorKey.clear();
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
        "n=0\n"
        "while [ ! -f \"$M10_OUT.done\" ] && [ \"$n\" -lt 90 ]; do sleep 1; n=$((n+1)); done\n"
        "if [ ! -f \"$M10_OUT.done\" ]; then\n"
        "echo \"Timed out waiting for m10-install-patcher.\"\n"
        "rm -rf \"$D\"\n"
        "exit 1\n"
        "fi\n"
        "cat \"$M10_OUT.done\"\n"
        "rm -rf \"$D\"\n");
    m_process.closeWriteChannel();
}

void MemoryPatch::processFinished(int exitCode, QProcess::ExitStatus status)
{
    if (!m_busy) {
        return;
    }

    const QByteArray data = m_process.readAll();
    const bool markerSeen = data.contains(kMarker);
    const bool addonVisible = QFile::exists(kAddonStart);
    const bool normalExit = status == QProcess::NormalExit;
    const bool ok = normalExit && exitCode == 0 && (markerSeen || addonVisible);
    m_headlessLimitMiB = readHeadlessLimitMiB();
    recordPatchResult(exitCode, normalExit, markerSeen, addonVisible, m_headlessLimitMiB);

    QFile file(kResultFile);
    if (file.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        file.write(data);
        file.close();
    }

    if (ok) {
        QSettings().setValue("memoryPatch/installed", true);
        m_errorKey.clear();
        m_installed = true;
    } else {
        m_errorKey = QLatin1String("headlessPatchInstallFailed");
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
    m_busy = false;
    recordPatchResult(-1, false, false, QFile::exists(kAddonStart), readHeadlessLimitMiB());
    fail(QLatin1String("headlessPatchInstallFailed"));
}
