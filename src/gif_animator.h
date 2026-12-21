#ifndef GIF_ANIMATOR_H
#define GIF_ANIMATOR_H

#include <bb/cascades/Image>
#include <QByteArray>
#include <QList>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QObject>
#include <QTimer>

class GifAnimator : public QObject
{
    Q_OBJECT
    Q_PROPERTY(QString source READ source WRITE setSource NOTIFY sourceChanged)
    Q_PROPERTY(bool active READ active WRITE setActive NOTIFY activeChanged)
    Q_PROPERTY(bool hasAnimation READ hasAnimation NOTIFY hasAnimationChanged)
    Q_PROPERTY(bb::cascades::Image frame READ frame NOTIFY frameChanged)

public:
    explicit GifAnimator(QObject *parent = 0);
    virtual ~GifAnimator();

    static void configure(const QString &baseUrl, const QByteArray &token);

    QString source() const;
    void setSource(const QString &src);

    bool active() const;
    void setActive(bool on);

    bool hasAnimation() const;
    bb::cascades::Image frame() const;

Q_SIGNALS:
    void sourceChanged();
    void activeChanged();
    void hasAnimationChanged();
    void frameChanged();

private Q_SLOTS:
    void onTick();
    void onFramesFinished();

private:
    void resetAnimation();
    void loadIfNeeded();
    void startFromFrames(const QList<bb::cascades::Image> &frames, int delayMs);

    QString m_source;
    bool m_active;
    bool m_hasAnimation;
    QList<bb::cascades::Image> m_frames;
    int m_index;
    int m_delayMs;
    QTimer *m_timer;
    QNetworkReply *m_reply;
};

#endif
