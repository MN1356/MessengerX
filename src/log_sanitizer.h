#ifndef LOG_SANITIZER_H
#define LOG_SANITIZER_H

#include <QRegExp>
#include <QString>

// Runs on every log line before writing to shared storage so credentials never leak.
namespace LogSanitizer {

inline bool isNoise(const QString &m)
{
    return m.contains(QLatin1String("FilePicker destructor"))
        || m.contains(QLatin1String("pushPage : mNavigationStack"))
        || m.contains(QLatin1String("NavigationPaneOnFwdTransitionDone"))
        || m.contains(QLatin1String("Encountered unexpected parent QObject"))
        || m.contains(QLatin1String("Skipping dependency with no reference"))
        || m.contains(QLatin1String("Skipping dependency with unrecognized type"))
        || m.contains(QLatin1String("Unknown dependency in sp"))
        || m.trimmed() == QLatin1String("Invalid URL:");
}

inline QString shorten(const QString &v)
{
    return v.left(3) + QLatin1String("***(") + QString::number(v.length()) + QLatin1Char(')');
}

inline bool mayContainSecret(const QString &m)
{
    if (m.contains(QLatin1Char('?')) || m.contains(QLatin1Char('&'))) {
        return true;
    }
    static const char *words[] = {
        "cookie", "c_user", "datr", "fb_dtsg", "token", "key",
        "secret", "password", "authorization", "xs=", "fr=", 0
    };
    for (int i = 0; words[i]; ++i) {
        if (m.contains(QLatin1String(words[i]), Qt::CaseInsensitive)) {
            return true;
        }
    }
    int run = 0;
    const int n = m.length();
    for (int i = 0; i < n; ++i) {
        const ushort c = m.at(i).unicode();
        const bool tok = (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
                         || c == '_' || c == '+' || c == '=' || c == '-';
        if (tok) {
            if (++run >= 32) {
                return true;
            }
        } else {
            run = 0;
        }
    }
    return false;
}

inline QString sanitize(QString m)
{
    if (!mayContainSecret(m)) {
        return m;
    }
    m.replace(QRegExp("(set-cookie|cookie)\\s*:[^\\n]*", Qt::CaseInsensitive), "\\1: ***");

    QRegExp named("(xs|c_user|datr|sb|fr|fb_dtsg|X-MessengerX-Token|token|secret|password|authorization)"
                  "(\"?\\s*[=:]\\s*\"?)([^\\s&;,\"'<>]{4,})",
                  Qt::CaseInsensitive);
    m.replace(named, "\\1\\2***");

    QRegExp query("([?&][A-Za-z_]*(?:token|key|sig|sign|secret|sess|auth|params|data)[A-Za-z_]*=)[^&\\s\"']+",
                  Qt::CaseInsensitive);
    m.replace(query, "\\1***");

    QRegExp opaque("[A-Za-z0-9_+=-]{32,}");
    int pos = 0;
    while (pos < m.length() && (pos = opaque.indexIn(m, pos)) != -1) {
        const int matchLen = opaque.matchedLength();
        if (matchLen <= 0) {
            break;
        }
        const QString r = shorten(opaque.cap(0));
        m.replace(pos, matchLen, r);
        pos += r.length();
    }
    return m;
}

}

#endif
