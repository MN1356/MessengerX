#ifndef MEMORY_PATCH_H
#define MEMORY_PATCH_H

#include <QObject>
#include <QProcess>
#include <QString>

class MemoryPatch : public QObject
{
    Q_OBJECT
    Q_PROPERTY(bool busy READ busy NOTIFY changed)
    Q_PROPERTY(bool rootAvailable READ rootAvailable NOTIFY changed)
    Q_PROPERTY(bool installed READ installed NOTIFY changed)
    Q_PROPERTY(bool active READ active NOTIFY changed)
    Q_PROPERTY(int headlessLimitMiB READ headlessLimitMiB NOTIFY changed)
    Q_PROPERTY(QString errorKey READ errorKey NOTIFY changed)

public:
    explicit MemoryPatch(QObject *parent = 0);

    bool busy() const { return m_busy; }
    bool rootAvailable() const { return !m_helper.isEmpty(); }
    bool installed() const { return m_installed; }
    bool active() const { return m_headlessLimitMiB >= 128; }
    int headlessLimitMiB() const { return m_headlessLimitMiB; }
    QString errorKey() const { return m_errorKey; }

    Q_INVOKABLE void refreshStatus();
    Q_INVOKABLE void install();
    Q_INVOKABLE void closeApp();

Q_SIGNALS:
    void changed();
    void finished(bool ok);

private Q_SLOTS:
    void processFinished(int exitCode, QProcess::ExitStatus status);
    void processError(QProcess::ProcessError error);

private:
    void runRoot(const QString &commands, const QString &zip);
    void fail(const QString &errorKey);

    QString m_helper;
    QString m_errorKey;
    bool m_installed;
    int m_headlessLimitMiB;
    bool m_busy;
    QProcess m_process;
};

#endif
