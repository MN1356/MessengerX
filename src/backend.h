#ifndef BACKEND_H
#define BACKEND_H

#include "call_audio.h"
#include "call_video.h"
#include "hub_integration.h"
#include "voice_recorder.h"

#include <bb/cascades/ArrayDataModel>
#include <bb/cascades/DataModel>
#include <bb/cascades/Image>
#include <bb/platform/DeviceLockState>
#include <bb/platform/NotificationResult>
#include <bb/system/SystemUiResult>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QObject>
#include <QProcess>
#include <QSet>
#include <QTimer>
#include <QVariantMap>

namespace bb {
namespace platform {
class HomeScreen;
class NotificationDialog;
}
namespace system {
class CardDoneMessage;
class InvokeManager;
class InvokeRequest;
class SystemListDialog;
class SystemUiButton;
}
}

class BpsGeoLocator;
class BpsProximityMonitor;

class Backend : public QObject
{
    Q_OBJECT
    Q_PROPERTY(bool daemonReady READ daemonReady NOTIFY stateChanged)
    Q_PROPERTY(bool loggedIn READ loggedIn NOTIFY stateChanged)
    Q_PROPERTY(bool connected READ connected NOTIFY stateChanged)
    Q_PROPERTY(bool e2eeConnected READ e2eeConnected NOTIFY stateChanged)
    Q_PROPERTY(QString e2eeStatus READ e2eeStatus NOTIFY stateChanged)
    Q_PROPERTY(bool historyEnrolled READ historyEnrolled NOTIFY stateChanged)
    Q_PROPERTY(QString historyStatus READ historyStatus NOTIFY stateChanged)
    Q_PROPERTY(QString pinError READ pinError NOTIFY stateChanged)
    Q_PROPERTY(bool pinBusy READ pinBusy NOTIFY stateChanged)
    Q_PROPERTY(bool busy READ busy NOTIFY busyChanged)
    Q_PROPERTY(QString userName READ userName NOTIFY stateChanged)
    Q_PROPERTY(QString userId READ userId NOTIFY stateChanged)
    Q_PROPERTY(QString userUsername READ userUsername NOTIFY stateChanged)
    Q_PROPERTY(QString userEmail READ userEmail NOTIFY stateChanged)
    Q_PROPERTY(QString userAvatarUrl READ userAvatarUrl NOTIFY stateChanged)
    Q_PROPERTY(QString userInitials READ userInitials NOTIFY stateChanged)
    Q_PROPERTY(QString statusText READ statusText NOTIFY stateChanged)
    Q_PROPERTY(QString lastError READ lastError NOTIFY stateChanged)
    Q_PROPERTY(QVariantMap downloads READ downloads NOTIFY downloadsChanged)
    Q_PROPERTY(QString activeThreadId READ activeThreadId NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadName READ activeThreadName NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadAvatarUrl READ activeThreadAvatarUrl NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadInitials READ activeThreadInitials NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadAvatarBg READ activeThreadAvatarBg NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadOnline READ activeThreadOnline NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadTypingText READ activeThreadTypingText NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadStatusText READ activeThreadStatusText NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadEncrypted READ activeThreadEncrypted NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadCanCall READ activeThreadCanCall NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadMuted READ activeThreadMuted NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadPinned READ activeThreadPinned NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadArchived READ activeThreadArchived NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadIsGroup READ activeThreadIsGroup NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadIsRequest READ activeThreadIsRequest NOTIFY activeThreadChanged)
    Q_PROPERTY(QVariantList activeThreadParticipants READ activeThreadParticipants NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadPinnedId READ activeThreadPinnedId NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadPinnedText READ activeThreadPinnedText NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadPinnedSender READ activeThreadPinnedSender NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadCustomEmoji READ activeThreadCustomEmoji NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadHasCustomEmoji READ activeThreadHasCustomEmoji NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadInviteLink READ activeThreadInviteLink NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadDescription READ activeThreadDescription NOTIFY activeThreadChanged)
    Q_PROPERTY(int activeThreadMemberCount READ activeThreadMemberCount NOTIFY activeThreadChanged)
    Q_PROPERTY(bool activeThreadIsCommunity READ activeThreadIsCommunity NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadDisappearingText READ activeThreadDisappearingText NOTIFY activeThreadChanged)
    Q_PROPERTY(QString activeThreadAccentColor READ activeThreadAccentColor NOTIFY activeThreadChanged)
    Q_PROPERTY(QString highlightedMessageId READ highlightedMessageId NOTIFY highlightedMessageChanged)
    Q_PROPERTY(QString activeThreadMediaSummary READ activeThreadMediaSummary NOTIFY activeThreadChanged)
    Q_PROPERTY(bool hasMoreHistory READ hasMoreHistory NOTIFY activeThreadChanged)
    Q_PROPERTY(QString chatError READ chatError NOTIFY activeThreadChanged)
    Q_PROPERTY(QString debugLogs READ debugLogs NOTIFY logsChanged)
    Q_PROPERTY(bool callActive READ callActive NOTIFY callChanged)
    Q_PROPERTY(QString callState READ callState NOTIFY callChanged)
    Q_PROPERTY(QString callCallerName READ callCallerName NOTIFY callChanged)
    Q_PROPERTY(QString callCallerAvatarUrl READ callCallerAvatarUrl NOTIFY callChanged)
    Q_PROPERTY(QString callType READ callType NOTIFY callChanged)
    Q_PROPERTY(bool callMuted READ callMuted NOTIFY callChanged)
    Q_PROPERTY(bool callCameraEnabled READ callCameraEnabled NOTIFY callChanged)
    Q_PROPERTY(bool callSpeaker READ callSpeaker NOTIFY callChanged)
    Q_PROPERTY(QString callAudioRoute READ callAudioRoute NOTIFY callChanged)
    Q_PROPERTY(bool callProximityNear READ callProximityNear NOTIFY callChanged)
    Q_PROPERTY(QString callDurationText READ callDurationText NOTIFY callChanged)
    Q_PROPERTY(bool callMinimized READ callMinimized WRITE setCallMinimized NOTIFY callChanged)
    Q_PROPERTY(bool callSheetOpen READ callSheetOpen NOTIFY callChanged)
    Q_PROPERTY(bb::cascades::Image remoteVideoImage READ remoteVideoImage NOTIFY remoteVideoChanged)
    Q_PROPERTY(bool hasRemoteVideo READ hasRemoteVideo NOTIFY remoteVideoChanged)
    Q_PROPERTY(bb::cascades::Image localVideoImage READ localVideoImage NOTIFY localVideoChanged)
    Q_PROPERTY(bool hasLocalVideo READ hasLocalVideo NOTIFY localVideoChanged)
    Q_PROPERTY(bool lightMode READ lightMode WRITE setLightMode NOTIFY themeChanged)
    Q_PROPERTY(bool compactMode READ compactMode WRITE setCompactMode NOTIFY compactModeChanged)
    Q_PROPERTY(bool bbmStyle READ bbmStyle WRITE setBbmStyle NOTIFY bbmStyleChanged)
    Q_PROPERTY(bool bbmSwitching READ bbmSwitching NOTIFY bbmSwitchingChanged)
    Q_PROPERTY(bool isPassport READ isPassport CONSTANT)
    Q_PROPERTY(bool showNicknames READ showNicknames WRITE setShowNicknames NOTIFY showNicknamesChanged)
    Q_PROPERTY(bool appLockEnabled READ appLockEnabled NOTIFY appLockChanged)
    Q_PROPERTY(bool appLocked READ appLocked NOTIFY appLockChanged)
    Q_PROPERTY(int appLockAutoSeconds READ appLockAutoSeconds WRITE setAppLockAutoSeconds NOTIFY appLockChanged)
    Q_PROPERTY(int fontSizeLevel READ fontSizeLevel WRITE setFontSizeLevel NOTIFY fontSizeLevelChanged)
    Q_PROPERTY(int messageFontPercent READ messageFontPercent NOTIFY fontSizeLevelChanged)
    Q_PROPERTY(int menuFontSizeLevel READ menuFontSizeLevel WRITE setMenuFontSizeLevel NOTIFY menuFontSizeLevelChanged)
    Q_PROPERTY(int menuFontPercent READ menuFontPercent NOTIFY menuFontSizeLevelChanged)
    Q_PROPERTY(bool showArchived READ showArchived WRITE setShowArchived NOTIFY archivedChanged)
    Q_PROPERTY(int archivedCount READ archivedCount NOTIFY archivedChanged)
    Q_PROPERTY(bool showRequests READ showRequests WRITE setShowRequests NOTIFY requestsChanged)
    Q_PROPERTY(int requestsCount READ requestsCount NOTIFY requestsChanged)
    Q_PROPERTY(bool showUnreadOnly READ showUnreadOnly WRITE setShowUnreadOnly NOTIFY unreadFilterChanged)
    Q_PROPERTY(QVariantList onlineThreads READ onlineThreads NOTIFY threadsSummaryChanged)
    Q_PROPERTY(QVariantList callHistory READ callHistory NOTIFY callHistoryChanged)
    Q_PROPERTY(QVariantList savedAccounts READ savedAccounts NOTIFY savedAccountsChanged)
    Q_PROPERTY(QString giphyApiKey READ giphyApiKey WRITE setGiphyApiKey NOTIFY giphyChanged)
    Q_PROPERTY(QVariantList gifResults READ gifResults NOTIFY gifResultsChanged)
    Q_PROPERTY(bool gifLoading READ gifLoading NOTIFY gifResultsChanged)
    Q_PROPERTY(QString gifError READ gifError NOTIFY gifResultsChanged)
    Q_PROPERTY(QVariantList stickerResults READ stickerResults NOTIFY stickerResultsChanged)
    Q_PROPERTY(bool stickerLoading READ stickerLoading NOTIFY stickerResultsChanged)
    Q_PROPERTY(QString stickerError READ stickerError NOTIFY stickerResultsChanged)
    Q_PROPERTY(bool compressImages READ compressImages WRITE setCompressImages NOTIFY compressImagesChanged)
    Q_PROPERTY(bool activeStatusVisible READ activeStatusVisible WRITE setActiveStatusVisible NOTIFY activeStatusChanged)
    Q_PROPERTY(bool sendReadReceipts READ sendReadReceipts WRITE setSendReadReceipts NOTIFY readReceiptsChanged)
    Q_PROPERTY(bool vibrateOnRing READ vibrateOnRing WRITE setVibrateOnRing NOTIFY vibrateOnRingChanged)
    Q_PROPERTY(QString cacheSizeText READ cacheSizeText NOTIFY cacheStatsChanged)
    Q_PROPERTY(int cacheFileCount READ cacheFileCount NOTIFY cacheStatsChanged)
    Q_PROPERTY(bb::cascades::DataModel *contactsModel READ contactsModel CONSTANT)
    Q_PROPERTY(int contactsCount READ contactsCount NOTIFY contactsChanged)
    Q_PROPERTY(bool contactSearching READ contactSearching NOTIFY contactSearchingChanged)
    Q_PROPERTY(bb::cascades::DataModel *storiesModel READ storiesModel CONSTANT)
    Q_PROPERTY(int storiesCount READ storiesCount NOTIFY storiesChanged)
    Q_PROPERTY(bool storiesLoading READ storiesLoading NOTIFY storiesChanged)
    Q_PROPERTY(QString storiesError READ storiesError NOTIFY storiesChanged)
    Q_PROPERTY(QVariantMap activeStoryBucket READ activeStoryBucket NOTIFY activeStoryChanged)
    Q_PROPERTY(QVariantList activeStoryCards READ activeStoryCards NOTIFY activeStoryChanged)
    Q_PROPERTY(bool storyBucketLoading READ storyBucketLoading NOTIFY activeStoryChanged)
    Q_PROPERTY(bool storyMediaLoading READ storyMediaLoading NOTIFY activeStoryChanged)
    Q_PROPERTY(QString language READ language WRITE setLanguage NOTIFY languageChanged)
    Q_PROPERTY(QVariantMap i18n READ i18n NOTIFY languageChanged)
    Q_PROPERTY(QString pageBg READ pageBg NOTIFY themeChanged)
    Q_PROPERTY(QString surfaceBg READ surfaceBg NOTIFY themeChanged)
    Q_PROPERTY(QString dividerColor READ dividerColor NOTIFY themeChanged)
    Q_PROPERTY(QString primaryText READ primaryText NOTIFY themeChanged)
    Q_PROPERTY(QString secondaryText READ secondaryText NOTIFY themeChanged)
    Q_PROPERTY(QString incomingBubbleBg READ incomingBubbleBg NOTIFY themeChanged)
    Q_PROPERTY(QString incomingText READ incomingText NOTIFY themeChanged)
    Q_PROPERTY(QString incomingSubCardBg READ incomingSubCardBg NOTIFY themeChanged)
    Q_PROPERTY(QString incomingLinkColor READ incomingLinkColor NOTIFY themeChanged)
    Q_PROPERTY(QString composerBarBg READ composerBarBg NOTIFY themeChanged)
    Q_PROPERTY(QString composerPillBg READ composerPillBg NOTIFY themeChanged)
    Q_PROPERTY(QString replyToId READ replyToId NOTIFY replyChanged)
    Q_PROPERTY(QString replyToSender READ replyToSender NOTIFY replyChanged)
    Q_PROPERTY(QString replyToText READ replyToText NOTIFY replyChanged)
    Q_PROPERTY(QString pendingShareText READ pendingShareText NOTIFY shareChanged)
    Q_PROPERTY(QString pendingSharePath READ pendingSharePath NOTIFY shareChanged)
    Q_PROPERTY(QString pendingShareLabel READ pendingShareLabel NOTIFY shareChanged)
    Q_PROPERTY(bool voiceRecording READ voiceRecording NOTIFY voiceChanged)
    Q_PROPERTY(QString voiceDurationText READ voiceDurationText NOTIFY voiceChanged)
    Q_PROPERTY(bool voicePreviewReady READ voicePreviewReady NOTIFY voiceChanged)
    Q_PROPERTY(QString voicePreviewPath READ voicePreviewPath NOTIFY voiceChanged)
    Q_PROPERTY(QString mediaPreviewPath READ mediaPreviewPath NOTIFY mediaPreviewChanged)
    Q_PROPERTY(QString mediaPreviewUrl READ mediaPreviewUrl NOTIFY mediaPreviewChanged)
    Q_PROPERTY(bool mediaPreviewBusy READ mediaPreviewBusy NOTIFY mediaPreviewChanged)
    Q_PROPERTY(bool liveLocationActive READ liveLocationActive NOTIFY liveLocationChanged)
    Q_PROPERTY(QString liveLocationRemainingText READ liveLocationRemainingText NOTIFY liveLocationChanged)
    Q_PROPERTY(int unreadTotal READ unreadTotal NOTIFY threadsSummaryChanged)
    Q_PROPERTY(QString latestThreadName READ latestThreadName NOTIFY threadsSummaryChanged)
    Q_PROPERTY(QString latestThreadSnippet READ latestThreadSnippet NOTIFY threadsSummaryChanged)
    Q_PROPERTY(QString savedXs READ savedXs NOTIFY stateChanged)
    Q_PROPERTY(QString savedCUser READ savedCUser NOTIFY stateChanged)
    Q_PROPERTY(QString savedDatr READ savedDatr NOTIFY stateChanged)
    Q_PROPERTY(QString nativeStepType READ nativeStepType NOTIFY nativeLoginChanged)
    Q_PROPERTY(QString nativeStepId READ nativeStepId NOTIFY nativeLoginChanged)
    Q_PROPERTY(QString nativeInstructions READ nativeInstructions NOTIFY nativeLoginChanged)
    Q_PROPERTY(bool nativeCanCancel READ nativeCanCancel NOTIFY nativeLoginChanged)
    Q_PROPERTY(QString nativeImageUrl READ nativeImageUrl NOTIFY nativeLoginChanged)
    Q_PROPERTY(QString nativeWebviewUrl READ nativeWebviewUrl NOTIFY nativeLoginChanged)
    Q_PROPERTY(QVariantList nativeFields READ nativeFields NOTIFY nativeLoginChanged)
    Q_PROPERTY(QString nativeSelectFieldId READ nativeSelectFieldId NOTIFY nativeLoginChanged)
    Q_PROPERTY(QVariantList nativeSelectOptions READ nativeSelectOptions NOTIFY nativeLoginChanged)
    Q_PROPERTY(QString threadFilter READ threadFilter WRITE setThreadFilter NOTIFY threadFilterChanged)
    Q_PROPERTY(QString appVersion READ appVersion CONSTANT)
    Q_PROPERTY(QString deviceModel READ deviceModel CONSTANT)
    Q_PROPERTY(bool updateChecking READ updateChecking NOTIFY updateChanged)
    Q_PROPERTY(bool updateAvailable READ updateAvailable NOTIFY updateChanged)
    Q_PROPERTY(bool updateBannerVisible READ updateBannerVisible NOTIFY updateChanged)
    Q_PROPERTY(QString updateVersion READ updateVersion NOTIFY updateChanged)
    Q_PROPERTY(QString updateChangelog READ updateChangelog NOTIFY updateChanged)
    Q_PROPERTY(QString updateChangelogHtml READ updateChangelogHtml NOTIFY updateChanged)
    Q_PROPERTY(QString updateReleaseUrl READ updateReleaseUrl NOTIFY updateChanged)
    Q_PROPERTY(bool updateDownloading READ updateDownloading NOTIFY updateChanged)
    Q_PROPERTY(int updateProgress READ updateProgress NOTIFY updateChanged)
    Q_PROPERTY(QString updateDownloadedPath READ updateDownloadedPath NOTIFY updateChanged)
    Q_PROPERTY(QString updateStatusText READ updateStatusText NOTIFY updateChanged)
    Q_PROPERTY(bool messagePopupVisible READ messagePopupVisible NOTIFY messagePopupChanged)
    Q_PROPERTY(QString messagePopupTitle READ messagePopupTitle NOTIFY messagePopupChanged)
    Q_PROPERTY(QString messagePopupBody READ messagePopupBody NOTIFY messagePopupChanged)
    Q_PROPERTY(QString messagePopupThreadId READ messagePopupThreadId NOTIFY messagePopupChanged)
    Q_PROPERTY(bb::cascades::DataModel *threadsModel READ threadsModel CONSTANT)
    Q_PROPERTY(bb::cascades::DataModel *communityThreadsModel READ communityThreadsModel CONSTANT)
    Q_PROPERTY(QString activeCommunityId READ activeCommunityId NOTIFY activeCommunityChanged)
    Q_PROPERTY(QString activeCommunityName READ activeCommunityName NOTIFY activeCommunityChanged)
    Q_PROPERTY(bb::cascades::DataModel *messagesModel READ messagesModel CONSTANT)

public:
    explicit Backend(QObject *parent = 0);
    ~Backend();

    bool daemonReady() const;
    bool loggedIn() const;
    bool connected() const;
    bool e2eeConnected() const;
    QString e2eeStatus() const;
    bool historyEnrolled() const;
    QString historyStatus() const;
    QString pinError() const;
    bool pinBusy() const;
    bool messagePopupVisible() const;
    QString messagePopupTitle() const;
    QString messagePopupBody() const;
    QString messagePopupThreadId() const;
    bool busy() const;
    QString userName() const;
    QString userId() const;
    QString userUsername() const;
    QString userEmail() const;
    QString userAvatarUrl() const;
    QString userInitials() const;
    QString appVersion() const;
    QString deviceModel() const;
    bool updateChecking() const;
    bool updateAvailable() const;
    bool updateBannerVisible() const;
    QString updateVersion() const;
    QString updateChangelog() const;
    QString updateChangelogHtml() const;
    QString updateReleaseUrl() const;
    bool updateDownloading() const;
    int updateProgress() const;
    QString updateDownloadedPath() const;
    QString updateStatusText() const;
    QString statusText() const;
    QString lastError() const;
    Q_INVOKABLE bool hasMessageRow(const QString &id) const { return m_messageIds.contains(id); }
    QVariantMap downloads() const { return m_downloads; }
    QString activeThreadId() const;
    QString activeThreadName() const;
    QString activeThreadAvatarUrl() const;
    QString activeThreadInitials() const;
    QString activeThreadAvatarBg() const;
    bool activeThreadOnline() const;
    QString activeThreadTypingText() const;
    QString activeThreadStatusText() const;
    bool activeThreadEncrypted() const;
    bool activeThreadCanCall() const;
    bool activeThreadMuted() const;
    bool activeThreadPinned() const;
    bool activeThreadArchived() const;
    bool activeThreadIsGroup() const;
    bool activeThreadIsRequest() const;
    QVariantList activeThreadParticipants() const;
    QString activeThreadPinnedId() const;
    QString activeThreadPinnedText() const;
    QString activeThreadPinnedSender() const;
    QString activeThreadCustomEmoji() const;
    bool activeThreadHasCustomEmoji() const;
    QString activeThreadInviteLink() const;
    QString activeThreadDescription() const;
    int activeThreadMemberCount() const;
    bool activeThreadIsCommunity() const;
    QString activeThreadDisappearingText() const;
    QString activeThreadAccentColor() const;
    QString highlightedMessageId() const;
    QString activeThreadMediaSummary() const;
    bool hasMoreHistory() const;
    QString chatError() const;
    QString debugLogs() const;
    bool callActive() const;
    QString callState() const;
    QString callCallerName() const;
    QString callCallerAvatarUrl() const;
    QString callType() const;
    bool callMuted() const;
    bool callCameraEnabled() const;
    bool callSpeaker() const;
    QString callAudioRoute() const;
    bool callProximityNear() const;
    QString callDurationText() const;
    bool callMinimized() const;
    bool callSheetOpen() const { return m_callSheetOpen; }
    bb::cascades::Image remoteVideoImage() const;
    bool hasRemoteVideo() const;
    bb::cascades::Image localVideoImage() const;
    bool hasLocalVideo() const;
    bool lightMode() const;
    bool compactMode() const;
    bool bbmStyle() const;
    bool bbmSwitching() const;
    bool isPassport() const;
    bool showNicknames() const;
    int fontSizeLevel() const;
    int messageFontPercent() const;
    int menuFontSizeLevel() const;
    int menuFontPercent() const;
    bool showArchived() const;
    int archivedCount() const;
    bool showRequests() const;
    int requestsCount() const;
    bool showUnreadOnly() const;
    QVariantList onlineThreads() const;
    QVariantList callHistory() const;
    QVariantList savedAccounts() const;
    QString giphyApiKey() const;
    QVariantList gifResults() const;
    bool gifLoading() const;
    QString gifError() const;
    QVariantList stickerResults() const;
    bool stickerLoading() const;
    QString stickerError() const;
    bool compressImages() const;
    bool activeStatusVisible() const;
    bool sendReadReceipts() const;
    bool vibrateOnRing() const;
    QString cacheSizeText() const;
    int cacheFileCount() const;
    bb::cascades::DataModel *contactsModel() const;
    int contactsCount() const;
    bool contactSearching() const;
    bb::cascades::DataModel *storiesModel() const;
    int storiesCount() const;
    bool storiesLoading() const;
    QString storiesError() const;
    QVariantMap activeStoryBucket() const;
    QVariantList activeStoryCards() const;
    bool storyBucketLoading() const;
    bool storyMediaLoading() const;
    QString language() const;
    QVariantMap i18n() const;
    QString pageBg() const;
    QString surfaceBg() const;
    QString dividerColor() const;
    QString primaryText() const;
    QString secondaryText() const;
    QString incomingBubbleBg() const;
    QString incomingText() const;
    QString incomingSubCardBg() const;
    QString incomingLinkColor() const;
    QString composerBarBg() const;
    QString composerPillBg() const;
    QString replyToId() const;
    QString replyToSender() const;
    QString replyToText() const;
    QString pendingShareText() const;
    QString pendingSharePath() const;
    QString pendingShareLabel() const;
    bool voiceRecording() const;
    QString voiceDurationText() const;
    bool voicePreviewReady() const;
    QString voicePreviewPath() const;
    QString mediaPreviewPath() const;
    QString mediaPreviewUrl() const;
    bool mediaPreviewBusy() const;
    bool liveLocationActive() const;
    QString liveLocationRemainingText() const;
    int unreadTotal() const;
    QString latestThreadName() const;
    QString latestThreadSnippet() const;
    QString savedXs() const;
    QString savedCUser() const;
    QString savedDatr() const;
    QString nativeStepType() const;
    QString nativeStepId() const;
    QString nativeInstructions() const;
    bool nativeCanCancel() const;
    QString nativeImageUrl() const;
    QString nativeWebviewUrl() const;
    QVariantList nativeFields() const;
    QString nativeSelectFieldId() const;
    QVariantList nativeSelectOptions() const;
    QString threadFilter() const;
    bb::cascades::DataModel *threadsModel() const;
    bb::cascades::DataModel *communityThreadsModel() const;
    QString activeCommunityId() const;
    QString activeCommunityName() const;
    bb::cascades::DataModel *messagesModel() const;

    Q_INVOKABLE void login(const QString &xs, const QString &cUser, const QString &datr);
    Q_INVOKABLE void loginBundle(const QString &xs, const QString &cUser, const QString &datr, const QString &rawCookies);
    Q_INVOKABLE void startNativeLogin(const QString &platform = QString());
    Q_INVOKABLE void submitNativeLogin(const QVariantMap &inputs, const QString &cookiesRaw = QString());
    Q_INVOKABLE void cancelNativeLogin();
    Q_INVOKABLE void resetNativeLogin();
    Q_INVOKABLE QVariantMap extractCookieFields(const QString &raw) const;
    Q_INVOKABLE void logout();
    Q_INVOKABLE void refreshThreads();
    Q_INVOKABLE void loadMoreThreads();
    Q_INVOKABLE void setThreadFilter(const QString &filter);
    Q_INVOKABLE void openThread(const QString &threadId, const QString &threadName, bool encrypted);
    Q_INVOKABLE void openCommunity(const QString &communityId, const QString &communityName);
    Q_INVOKABLE void closeCommunity();
    Q_INVOKABLE void setCommunityCustomName(const QString &communityId, const QString &name);
    Q_INVOKABLE QString loadOlderMessages();
    Q_INVOKABLE void reconnectE2EE();
    Q_INVOKABLE void restoreHistoryPin(const QString &pin);
    Q_INVOKABLE void fetchLogs();
    Q_INVOKABLE void closeThread();
    Q_INVOKABLE void sendMessage(const QString &text);
    Q_INVOKABLE void sendMessageWithMentions(const QString &text, const QVariantList &mentions);
    Q_INVOKABLE void sendQuickEmoji(const QString &emoji, int hotSize = 0);
    Q_INVOKABLE QVariantList messageReactionDetails(const QString &messageId) const;
    Q_INVOKABLE QVariantMap nextAudioMessage(const QString &currentPath) const;
    Q_INVOKABLE QString preparePlayableAudioUri(const QString &filePath);
    Q_INVOKABLE void preparePlayableAudioAsync(const QString &filePath, const QString &title);
    Q_INVOKABLE void retryFailedMessage(const QString &localId);
    Q_INVOKABLE void sendMedia(const QString &filePath);
    Q_INVOKABLE void sendMediaWithCaption(const QString &filePath, const QString &caption);
    Q_INVOKABLE void openMediaPreview(const QString &filePath);
    Q_INVOKABLE void rotatePreviewImage();
    Q_INVOKABLE void sendMediaBatch(const QStringList &filePaths);
    Q_INVOKABLE void sendMediaSelection(const QStringList &filePaths, const QString &caption, bool compress);
    Q_INVOKABLE void setReplyTarget(const QString &msgId, const QString &sender, const QString &text);
    Q_INVOKABLE void clearReplyTarget();
    Q_INVOKABLE void unsendMessage(const QString &msgId);
    Q_INVOKABLE void deleteMessageForMe(const QString &msgId);
    Q_INVOKABLE void notifyTyping(bool hasText);
    Q_INVOKABLE void reactMessage(const QString &messageId, const QString &emoji);
    Q_INVOKABLE void editMessage(const QString &messageId, const QString &text);
    Q_INVOKABLE void forwardMessage(const QString &messageId, const QString &targetThreadId);
    Q_INVOKABLE void bulkForwardMessages(const QStringList &messageIds, const QString &targetThreadId);
    Q_INVOKABLE void bulkUnsendMessages(const QStringList &messageIds);
    Q_INVOKABLE QVariantList allThreadsList() const;
    Q_INVOKABLE void searchContacts(const QString &query = QString());
    Q_INVOKABLE void loadStories(bool force = false);
    Q_INVOKABLE void resumeStoryPreviews();
    Q_INVOKABLE void freezeStories();
    Q_INVOKABLE void openStoryBucket(const QString &bucketId, bool force = false);
    Q_INVOKABLE void fetchStoryCardMedia(const QString &bucketId, const QString &cardId);
    Q_INVOKABLE void openMetaAI();
    Q_INVOKABLE void toggleArchiveThread(const QString &threadId);
    Q_INVOKABLE void togglePinThread(const QString &threadId);
    Q_INVOKABLE void bulkArchiveThreads(const QStringList &threadIds, bool archive);
    Q_INVOKABLE void bulkMarkReadThreads(const QStringList &threadIds);
    Q_INVOKABLE void setShowArchived(bool on);
    Q_INVOKABLE void setShowRequests(bool on);
    Q_INVOKABLE void setShowUnreadOnly(bool on);
    Q_INVOKABLE void setThreadAccentColor(const QString &threadId, const QString &hexColor);
    Q_INVOKABLE QString emojiAssetUrl(const QString &emoji) const;
    Q_INVOKABLE int findMessageRowIndex(const QString &messageId);
    Q_INVOKABLE void acceptMessageRequest(const QString &threadId);
    Q_INVOKABLE void deleteThread(const QString &threadId);
    Q_INVOKABLE void markThreadUnread(const QString &threadId);
    Q_INVOKABLE void blockUser(const QString &userId, bool block);
    Q_INVOKABLE void saveDraft(const QString &threadId, const QString &text);
    Q_INVOKABLE QString draftForThread(const QString &threadId) const;
    Q_INVOKABLE void muteActiveThread(int durationMinutes);
    Q_INVOKABLE void fetchActiveThreadParticipants();
    Q_INVOKABLE void refreshActiveThreadInfo();
    Q_INVOKABLE void renameActiveThread(const QString &name);
    Q_INVOKABLE void setActiveThreadImage(const QString &filePath);
    Q_INVOKABLE void addActiveThreadParticipants(const QStringList &participantIds);
    Q_INVOKABLE void removeActiveThreadParticipant(const QString &contactId);
    Q_INVOKABLE void leaveActiveGroup();
    Q_INVOKABLE void setActiveThreadAdmin(const QString &contactId, bool isAdmin);
    Q_INVOKABLE void setCompressImages(bool on);
    Q_INVOKABLE void setVibrateOnRing(bool on);
    Q_INVOKABLE void setActiveStatusVisible(bool on);
    Q_INVOKABLE void setSendReadReceipts(bool on);
    Q_INVOKABLE void setThreadNickname(const QString &contactId, const QString &nickname);
    Q_INVOKABLE void setThreadQuickEmoji(const QString &emoji);
    Q_INVOKABLE void setPinnedMessage(const QString &messageId, bool pin);
    Q_INVOKABLE void bumpMessage(const QString &messageId);
    Q_INVOKABLE void setThreadDisappearing(int ttlSeconds);
    Q_INVOKABLE void setActiveThreadRestricted(bool restricted);
    Q_INVOKABLE void refreshCacheStats();
    Q_INVOKABLE void clearMediaCache();
    Q_INVOKABLE void setFontSizeLevel(int level);
    Q_INVOKABLE void setMenuFontSizeLevel(int level);
    Q_INVOKABLE int fontPercentForLevel(int level) const;
    Q_INVOKABLE void votePoll(const QString &pollId, const QVariantList &selectedOptionIds);
    Q_INVOKABLE void votePollWithAdded(const QString &pollId, const QVariantList &selectedOptionIds, const QStringList &addedOptions);
    Q_INVOKABLE void createPoll(const QString &question, const QStringList &options);
    Q_INVOKABLE void createGroup(const QStringList &participantIds, const QString &name);
    Q_INVOKABLE void expandSystemRun(const QString &runKey);
    Q_INVOKABLE void startCall(const QString &callType = QString("voice"));
    Q_INVOKABLE void fetchCallHistory();
    Q_INVOKABLE void startCallToThread(const QString &threadId, const QString &threadName, bool encrypted, const QString &callType = QString("voice"));
    Q_INVOKABLE void fetchSavedAccounts();
    Q_INVOKABLE void switchAccount(const QString &userId);
    Q_INVOKABLE void removeSavedAccount(const QString &userId);
    Q_INVOKABLE void setGiphyApiKey(const QString &key);
    Q_INVOKABLE void searchGifs(const QString &query = QString());
    Q_INVOKABLE void searchStickers(const QString &query = QString());
    Q_INVOKABLE void sendGif(const QString &gifUrl);
    Q_INVOKABLE void acceptCall();
    Q_INVOKABLE void hangupCall();
    Q_INVOKABLE void toggleMute();
    Q_INVOKABLE void toggleCamera();
    Q_INVOKABLE void upgradeToVideoCall();
    Q_INVOKABLE void toggleSpeaker();
    Q_INVOKABLE void setCallAudioRoute(const QString &route);
    Q_INVOKABLE void switchCallCamera();
    Q_INVOKABLE void setCallMinimized(bool minimized);
    Q_INVOKABLE void setCallSheetOpen(bool open);
    Q_INVOKABLE void setLightMode(bool on);
    Q_INVOKABLE void toggleLightMode();
    Q_INVOKABLE void setCompactMode(bool on);
    Q_INVOKABLE void setBbmStyle(bool on);
    Q_INVOKABLE void requestBbmStyleSwitch(bool on);
    Q_INVOKABLE void setShowNicknames(bool on);
    bool appLockEnabled() const;
    bool appLocked() const;
    int appLockAutoSeconds() const;
    Q_INVOKABLE void setAppLockAutoSeconds(int seconds);
    Q_INVOKABLE bool setAppLockPin(const QString &pin);
    Q_INVOKABLE bool disableAppLock(const QString &currentPin);
    Q_INVOKABLE bool unlockApp(const QString &pin);
    Q_INVOKABLE void lockAppNow();
    Q_INVOKABLE void exportActiveThread();
    Q_INVOKABLE void toggleCompactMode();
    Q_INVOKABLE void setLanguage(const QString &lang);
    Q_INVOKABLE void openUrl(const QString &url);
    Q_INVOKABLE void openUrlIn(const QString &url);
    Q_INVOKABLE void openFile(const QString &path, const QString &fileName, const QString &mimeType);
    Q_INVOKABLE void openSharedFile(const QString &messageId);
    Q_INVOKABLE void saveImage(const QString &path);
    Q_INVOKABLE void copyText(const QString &text);
    Q_INVOKABLE bool copyImageToClipboard(const QString &path);
    Q_INVOKABLE void openInPicturesCard(const QString &path);
    Q_INVOKABLE void shareImageExternal(const QString &path);
    Q_INVOKABLE void shareTextExternal(const QString &text);
    Q_INVOKABLE void exportCombinedLogs();
    Q_INVOKABLE void clearPendingShare();
    Q_INVOKABLE void sendPendingShareToActiveThread();
    Q_INVOKABLE void startVoiceRecord();
    Q_INVOKABLE void stopVoiceForPreview();
    Q_INVOKABLE void sendRecordedVoice();
    Q_INVOKABLE void stopAndSendVoice();
    Q_INVOKABLE void cancelVoiceRecord();
    Q_INVOKABLE void captureCameraPhoto();
    Q_INVOKABLE void sendCurrentLocation();
    Q_INVOKABLE void startLiveLocation(int durationMinutes);
    Q_INVOKABLE void stopLiveLocation();
    Q_INVOKABLE void toggleActiveThreadMuted();
    Q_INVOKABLE void toggleActiveThreadPinned();
    Q_INVOKABLE void toggleActiveThreadArchived();
    Q_INVOKABLE void openActiveThreadProfile();
    Q_INVOKABLE QStringList activeThreadPhotoUrls(int limit) const;
    Q_INVOKABLE QVariantMap activeThreadSharedPage(const QString &category, const QString &beforeTime, const QString &beforeId) const;
    Q_INVOKABLE QVariantMap searchActiveMessages(const QString &query, const QString &beforeTime, const QString &beforeId) const;
    Q_INVOKABLE void checkForUpdates(bool manual = true);
    Q_INVOKABLE void downloadUpdate();
    Q_INVOKABLE void dismissUpdateBanner();
    Q_INVOKABLE void openMessagePopup();
    Q_INVOKABLE void dismissMessagePopup();
    Q_INVOKABLE void pauseMessagePopupTimer();
    Q_INVOKABLE void sendQuickReply(const QString &threadId, const QString &text);

public Q_SLOTS:
    void shutdown();

Q_SIGNALS:
    void stateChanged();
    void nativeLoginChanged();
    void threadFilterChanged();
    void threadsSummaryChanged();
    void busyChanged();
    void downloadsChanged();
    void activeThreadChanged();
    void activeCommunityChanged();
    void logsChanged();
    void callChanged();
    void remoteVideoChanged();
    void localVideoChanged();
    void themeChanged();
    void compactModeChanged();
    void bbmStyleChanged();
    void bbmSwitchingChanged();
    void showNicknamesChanged();
    void fontSizeLevelChanged();
    void menuFontSizeLevelChanged();
    void archivedChanged();
    void requestsChanged();
    void unreadFilterChanged();
    void highlightedMessageChanged();
    void historyPageFinished(const QString &requestId, bool loaded);
    void callHistoryChanged();
    void savedAccountsChanged();
    void appLockChanged();
    void giphyChanged();
    void gifResultsChanged();
    void stickerResultsChanged();
    void compressImagesChanged();
    void activeStatusChanged();
    void readReceiptsChanged();
    void vibrateOnRingChanged();
    void cacheStatsChanged();
    void languageChanged();
    void replyChanged();
    void shareChanged();
    void voiceChanged();
    void mediaPreviewChanged();
    void liveLocationChanged();
    void updateChanged();
    void messagePopupChanged();
    void contactsChanged();
    void contactSearchingChanged();
    void storiesChanged();
    void activeStoryChanged();
    void openThreadRequested(const QString &threadId, const QString &threadName, bool encrypted);
    void toast(const QString &message);
    void loginSucceeded();
    void pinSucceeded();
    void messageSent();
    void audioPrepared(const QString &rawPath, const QString &title, const QString &playableUri);

private Q_SLOTS:
    void probeHealth();
    void onHealthFinished();
    void onLoginFinished();
    void onNativeLoginFinished();
    void onNativeCancelFinished();
    void onLogoutFinished();
    void onPinFinished();
    void doRefreshThreads();
    void flushThreadsModelRebuild();
    void flushMessagesModelRebuild();
    void flushDrafts();
    void onThreadsFinished();
    void completeBbmStyleSwitch();
    void onMoreThreadsFinished();
    void runGlobalSearch();
    void onGlobalSearchFinished();
    void onMessagesFinished();
    void onHistoryFinished();
    void onSendFinished();
    void onSendMediaFinished();
    void onReactFinished();
    void onEditFinished();
    void onForwardFinished();
    void onContactsFinished();
    void onContactSearchTimeout();
    void onStoriesFinished();
    void onStoryPreviewsFinished();
    void onStoryBucketFinished();
    void onStoryMediaFinished();
    void onVotePollFinished();
    void onCreatePollFinished();
    void onCreateGroupFinished();
    void onUnsendFinished();
    void onParticipantsFinished();
    void onThreadActionFinished();
    void onBlockUserFinished();
    void onCacheStatsFinished();
    void onClearCacheFinished();
    void onTypingTimeout();
    void onPeerTypingTimeout();
    void onStartCallFinished();
    void onAcceptCallFinished();
    void onHangupCallFinished();
    void onLogsFinished();
    void onCallTick();
    void pollEvents();
    void onEventsFinished();
    void onNotificationClaimFinished();
    void onDaemonOutput();
    void onDaemonError(QProcess::ProcessError err);
    void onDaemonFinished(int exitCode, QProcess::ExitStatus exitStatus);
    void onHeadlessInvokeFinished();
    void onOpenUrlQueryFinished();
    void onOpenUrlDialogFinished(bb::system::SystemUiResult::Type result);
    void onAudioRouteDialogFinished(bb::system::SystemUiResult::Type result);
    void onAppFullscreen();
    void onAppBackgrounded();
    void onAppAsleep();
    void onAppAwake();
    void onDeviceLockStateChanged(bb::platform::DeviceLockState::Type newState);
    void onInvoked(const bb::system::InvokeRequest &req);
    void onChildCardDone(const bb::system::CardDoneMessage &message);
    void onGeoTimeout();
    void onLiveLocationTick();
    void onIncomingCallDialogFinished(bb::platform::NotificationResult::Type result);
    void onVoiceTick();
    void onRotatePhotoFinished();
    void onRemoteVideoFrameReady();
    void onRemoteVideoIdle();
    void flushOutboxQueue();
    void onLocalVideoFrameReady();
    void onAudioDecoded(const QString &rawPath, const QString &title, const QString &playableUri);
    void onUpdateCheckFinished();
    void onUpdateDownloadFinished();
    void onMessagePopupTimeout();
    void onHighlightTimeout();
    void onQuickReplyFinished();
    void onCallHistoryFinished();
    void onAccountsFinished();
    void onSwitchAccountFinished();
    void onGifsFinished();
    void onStickersFinished();
    void onSendGifFinished();
    void deferredStartupInit();

public:
    void onGeoFix(double lat, double lon);
    void onGeoError(const QString &err);
    void onProximityChanged(bool near);

private:
    void applyTheme();
    void updateCallProximity();
    void updateCallScreenIdleMode();
    void startDaemon();
    void invokeHeadlessStart();
    void acquireUiForegroundLock();
    void releaseUiForegroundLock();
    void acquireUiAliveLock();
    void releaseUiAliveLock();
    bool isHeadlessRunning() const;
    void setBusy(bool b);
    void postMessageNotification(const QString &threadId, const QVariantMap &msg);
    void clearThreadNotification(const QString &threadId);
    void showIncomingCallDialog(const QString &callerName, const QString &callType);
    void showActiveLockCallDialog(const QString &callerName);
    void dismissIncomingCallDialog();
    void stopCallMedia();
    void tryOpenPendingThread();
    void upsertSavedAccount();
    QVariantMap findThreadById(const QString &threadId) const;
    void applyStatusMap(const QVariantMap &m);
    void clearNativeLoginState();
    void uploadVoiceFile(const QString &path, int durMs);
    void scheduleThreadsModelRebuild();
    void scheduleMessagesModelRebuild();
    void saveActiveThreadToCache();
    void invalidateThreadCache(const QString &threadId);
    void clearThreadMsgCache();
    void executeSearchContacts(const QString &query);
    void startGiphySearch(const QString &endpoint, const QString &query, bool isSticker);
    void finishGiphySearch(QNetworkReply *reply, bool isSticker);
    void upsertThreadMap(const QVariantMap &rawThread, bool deferRebuild = false);
    void setThreadsList(const QVariantList &rawList);
    void rebuildThreadsModel();
    void rebuildCommunityThreadsModel();
    bool insertOrUpdateRawMessage(const QVariantMap &rawMsg);
    void rebuildMessagesModel();
    void appendOrPrependMessage(const QVariantMap &rawMsg, bool prependIfNew);
    QVariantMap normalizeThread(const QVariantMap &raw) const;
    QString localizeThreadSnippet(const QString &rawSnip) const;
    QVariantMap normalizeMessage(const QVariantMap &raw) const;
    QString formatTimestamp(qint64 ms, bool dateIfOlder) const;
    QString trKey(const char *key) const;
    bool isDeviceUnlocked() const;
    QVariant parseJsonReply(QNetworkReply *reply, QString *errorOut) const;
    QNetworkReply *postJson(const QString &path, const QVariantMap &payload);
    QNetworkReply *getRequest(const QString &path);

    QProcess *m_daemon;
    QNetworkAccessManager *m_nam;
    QTimer *m_healthTimer;
    QNetworkReply *m_eventsReply;
    QNetworkReply *m_nativeReply;
    QNetworkReply *m_nativeCancelReply;
    CallAudioPlayer *m_callAudio;
    CallVideoPlayer *m_callVideo;
    HubIntegration *m_hub;
    bb::system::InvokeManager *m_invoke;
    QUrl m_pendingOpenUrl;
    QStringList m_pendingOpenTargets;
    bb::platform::NotificationDialog *m_callNotifDialog;
    bb::system::SystemUiButton *m_callNotifAcceptBtn;
    bb::system::SystemUiButton *m_callNotifDeclineBtn;
    bool m_inLockCallDialog;

    QString m_callState;
    QString m_callCallerName;
    QString m_callCallerAvatarUrl;
    QString m_callType;
    bb::cascades::Image m_remoteVideoImage;
    bool m_hasRemoteVideo;
    bb::cascades::Image m_localVideoImage;
    bool m_hasLocalVideo;
    bool m_callMuted;
    bool m_callCameraEnabled;
    bool m_callSpeaker;
    int m_callAudioRoute;
    QString m_lastCallAudioRoute;
    bb::system::SystemListDialog *m_audioRouteDialog;
    QStringList m_audioRouteChoices;
    bool m_callProximityNear;
    bool m_callSheetOpen;
    BpsProximityMonitor *m_callProximity;
    bool m_callMinimized;
    int m_callSeconds;
    QTimer *m_callDurationTimer;
    QTimer *m_remoteVideoIdleTimer;
    QTimer *m_typingTimer;
    QTimer *m_peerTypingTimer;
    bool m_typingActive;
    QString m_lastSendThreadId;
    QString m_lastSendText;
    QString m_lastSendReplyTo;
    QVariantList m_outboxQueue;
    bool m_outboxFlushing;
    bool m_appLockEnabled;
    bool m_appLocked;
    QString m_appLockPinHash;
    int m_appLockAutoSeconds;
    qint64 m_backgroundedAtMs;
    qint64 m_lastSendMs;
    bool m_lightMode;
    bool m_compactMode;
    bool m_bbmStyle;
    bool m_bbmSwitching;
    bool m_bbmTargetStyle;
    QTimer *m_bbmSwitchTimeoutTimer;
    bool m_isPassport;
    bool m_showNicknames;
    int m_fontSizeLevel;
    int m_menuFontSizeLevel;
    bool m_showArchived;
    bool m_showRequests;
    bool m_showUnreadOnly;
    int m_requestsCount;
    QVariantList m_onlineThreads;
    QVariantList m_callHistory;
    QVariantList m_savedAccounts;
    bool m_compressImages;
    bool m_activeStatusVisible;
    bool m_sendReadReceipts;
    bool m_vibrateOnRing;
    QString m_cacheSizeText;
    int m_cacheFileCount;
    QString m_darkPageBg;
    QString m_language;
    QVariantMap m_i18n;
    int m_unreadTotal;
    QString m_latestThreadName;
    QString m_latestThreadSnippet;

    bool m_shuttingDown;
    bool m_daemonReady;
    bool m_loggedIn;
    bool m_connected;
    bool m_e2eeConnected;
    bool m_historyEnrolled;
    bool m_pinBusy;
    bool m_busy;
    bool m_polling;
    bool m_threadsRefreshing;
    bool m_threadsRefreshPending;
    QTimer *m_threadsRefreshTimer;
    QTimer *m_threadsRebuildTimer;
    QTimer *m_messagesRebuildTimer;
    struct CachedThreadMessages {
        QList<QVariantMap> rawMessages;
        QVariantList builtRows;
        QSet<QString> messageIds;
        QVariantList participants;
        bool hasMoreHistory;
    };
    QVariantList m_lastBuiltRows;
    QHash<QString, CachedThreadMessages> m_threadMsgCache;
    QStringList m_threadMsgCacheOrder;
    QString m_cachedMentionKey;
    QStringList m_cachedMentionNames;
    QHash<QString, QString> m_cachedParticipantAvatars;
    quint64 m_participantsVersion;
    QTimer *m_globalSearchTimer;
    QTimer *m_draftSaveTimer;
    qulonglong m_sinceSeq;
    QString m_eventStreamId;

    QString m_daemonExePath;
    QString m_baseUrl;
    QString m_userName;
    QString m_userId;
    QString m_userUsername;
    QString m_userEmail;
    QString m_userAvatarUrl;
    QString m_userInitials;
    QString m_appVersion;
    QString m_deviceModel;
    QString m_statusText;
    QString m_lastError;
    QString m_e2eeStatus;
    QString m_historyStatus;
    QString m_pinError;
    QString m_activeThreadId;
    QString m_activeThreadName;
    QString m_activeCommunityId;
    QString m_activeCommunityName;
    QString m_activeThreadAvatarUrl;
    QString m_activeThreadInitials;
    QString m_activeThreadAvatarBg;
    bool m_activeThreadOnline;
    qint64 m_activeThreadLastActiveMs;
    QString m_activeThreadTypingText;
    QString m_replyToId;
    QString m_replyToSender;
    QString m_replyToText;
    QString m_pendingShareText;
    QString m_pendingSharePath;
    QString m_pendingShareLabel;
    QString m_pendingOpenThreadId;
    QString m_chatError;
    QString m_debugLogs;
    bool m_activeThreadEncrypted;
    bool m_activeThreadCanCall;
    bool m_activeThreadIsGroup;
    bool m_activeThreadIsRequest;
    QVariantList m_activeThreadParticipants;
    QString m_activeThreadPinnedId;
    QString m_activeThreadPinnedText;
    QString m_activeThreadPinnedSender;
    QString m_activeThreadCustomEmoji;
    qint64 m_activeThreadThemeFbid;
    qint64 m_activeThreadDisappearingTtl;
    QString m_activeThreadInviteLink;
    QString m_activeThreadDescription;
    int m_activeThreadMemberCount;
    bool m_activeThreadIsCommunity;
    QHash<QString, QString> m_threadAccentColors;
    QString m_highlightedMessageId;
    QTimer *m_highlightTimer;
    qint64 m_activeThreadReadWatermarkMs;
    qint64 m_activeThreadDeliveredWatermarkMs;
    QHash<QString, QVariantMap> m_pendingMedia;
    void queueMedia(const QStringList &paths, const QString &caption, bool compress, qint64 voiceMs = 0);
    void startMediaUpload(QStringList ids);
    QHash<QString, QString> m_drafts;
    bool m_hasMoreHistory;
    quint64 m_chatRequestSerial;
    bool m_autoLoginTried;
    bool m_appFullscreen;
    bool m_appAsleep;
    bb::platform::HomeScreen *m_homeScreen;
    int m_uiFgLockFd;
    int m_uiAliveLockFd;
    int m_healthMissCount;
    bool m_healthInFlight;
    bool m_pendingCallAccept;
    bool m_pendingCallVideo;
    bool m_updateChecking;
    bool m_updateAvailable;
    QString m_updateVersion;
    QString m_updateChangelog;
    QString m_updateChangelogHtml;
    QString m_updateReleaseUrl;
    bool m_updateDownloading;
    int m_updateProgress;
    QString m_updateDownloadedPath;
    QString m_updateStatusText;
    QString m_dismissedUpdateVersion;
    bool m_updateManualCheck;
    bool m_autoUpdateChecked;
    VoiceRecorder *m_voiceRecorder;
    QTimer *m_voiceTimer;
    bool m_voiceRecording;
    int m_voiceSeconds;
    QString m_voiceFilePath;
    bool m_voicePreviewReady;
    int m_voicePreviewDurationMs;
    QString m_mediaPreviewPath;
    bool m_mediaPreviewBusy;
    quint64 m_mediaPreviewRevision;
    bool m_waitingCameraPhoto;
    BpsGeoLocator *m_geoLocator;
    QTimer *m_geoTimeout;
    bool m_liveLocationActive;
    QString m_liveLocationThreadId;
    qint64 m_liveLocationEndMs;
    qint64 m_liveLocationLastFixMs;
    QTimer *m_liveLocationTimer;
    bool m_messagePopupVisible;
    QString m_messagePopupTitle;
    QString m_messagePopupBody;
    QString m_messagePopupThreadId;
    QTimer *m_messagePopupTimer;
    QNetworkReply *m_gifReply;
    bool m_gifLoading;
    QString m_giphyApiKey;
    QString m_gifError;
    QVariantList m_gifResults;
    QNetworkReply *m_stickerReply;
    bool m_stickerLoading;
    QString m_stickerError;
    QVariantList m_stickerResults;

    QString m_savedXs;
    QString m_savedCUser;
    QString m_savedDatr;
    QString m_savedRaw;
    QString m_pendingXs;
    QString m_pendingCUser;
    QString m_pendingDatr;
    QString m_pendingRaw;

    QString m_nativeStepType;
    QString m_nativeStepId;
    QString m_nativeInstructions;
    bool m_nativeCanCancel;
    QString m_nativeImageUrl;
    QString m_nativeWebviewUrl;
    QVariantList m_nativeFields;
    QString m_nativeSelectFieldId;
    QVariantList m_nativeSelectOptions;

    QVariantList m_allThreads;
    QString m_threadFilter;
    QString m_lastGlobalSearchQuery;
    QMap<QString, QString> m_searchHitSnippets;
    QMap<QString, QString> m_communityNames;

    bb::cascades::ArrayDataModel *m_threadsModel;
    bb::cascades::ArrayDataModel *m_communityThreadsModel;
    bb::cascades::ArrayDataModel *m_messagesModel;
    bb::cascades::ArrayDataModel *m_contactsModel;
    QTimer *m_contactSearchTimer;
    QString m_pendingContactQuery;
    int m_contactSearchSeq;
    bool m_contactSearching;
    void pumpStoryPreviewQueue();
    QStringList m_storyPreviewQueue;
    bb::cascades::ArrayDataModel *m_storiesModel;
    QNetworkReply *m_storiesReply;
    QNetworkReply *m_storyPreviewReply;
    QNetworkReply *m_storyBucketReply;
    QNetworkReply *m_storyMediaReply;
    bool m_storiesActive;
    bool m_storiesLoading;
    QString m_storiesError;
    QVariantMap m_activeStoryBucket;
    QVariantList m_activeStoryCards;
    bool m_storyBucketLoading;
    bool m_storyMediaLoading;
    QList<QVariantMap> m_rawMessages;
    QVariantMap m_downloads;
    QSet<QString> m_messageIds;
    QSet<QString> m_expandedSystemRuns;
    QSet<QString> m_mutedThreads;
    QSet<QString> m_archivedThreads;
    QSet<QString> m_pinnedThreads;
};

#endif
