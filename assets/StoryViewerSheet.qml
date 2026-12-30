import bb.cascades 1.4
import bb.multimedia 1.0
import Messenger 1.0

Sheet {
    id: storyViewerSheet
    peekEnabled: false

    property variant bucketList: []
    property int bucketIndex: 0
    property string bucketId: ""
    property string ownerId: ""
    property string ownerName: ""
    property string avatarUrl: ""
    property variant cards: []
    property int cardIndex: 0
    property string currentMediaType: "photo"
    property string currentImageUrl: ""
    property string currentVideoUrl: ""
    property bool currentHasVideo: false
    property string currentCaption: ""
    property string currentBgColor: "#1877F2"
    property string currentTimeText: ""
    property string activeVideoPlayedUrl: ""
    property string requestedVideoCardId: ""
    property real videoRatio: 16.0 / 9.0
    property string videoErrorText: ""
    property real cardProgress: 0.0
    property bool replyFocused: false

    onCreationCompleted: {
        backend.activeStoryChanged.connect(storyViewerSheet.syncCards);
    }

    function openBucketList(list, idx) {
        storyViewerSheet.bucketList = (list && list.length > 0) ? list : [];
        var i = (idx >= 0 && idx < storyViewerSheet.bucketList.length) ? idx : 0;
        storyViewerSheet.bucketIndex = i;
        if (storyViewerSheet.bucketList.length > 0) {
            var b = storyViewerSheet.bucketList[i];
            storyViewerSheet.openBucket(b.id, b.owner_id, b.owner_name, b.avatar_url);
        }
    }

    function openBucket(bid, oid, oname, avUrl) {
        storyViewerSheet.bucketId = bid ? ("" + bid) : "";
        storyViewerSheet.ownerId = oid ? ("" + oid) : "";
        storyViewerSheet.ownerName = oname ? ("" + oname) : "";
        storyViewerSheet.avatarUrl = avUrl ? ("" + avUrl) : "";
        storyViewerSheet.cards = [];
        storyViewerSheet.cardIndex = 0;
        storyViewerSheet.activeVideoPlayedUrl = "";
        storyViewerSheet.requestedVideoCardId = "";
        storyViewerSheet.stopVideo();
        backend.openStoryBucket(storyViewerSheet.bucketId, false);
    }

    function stopVideo() {
        storyProgressTimer.stop();
        storyPlayer.stop();
        storyPlayer.reset();
        storyViewerSheet.activeVideoPlayedUrl = "";
        storyViewerSheet.videoErrorText = "";
        storyViewerSheet.cardProgress = 0.0;
    }

    function syncCards() {
        var b = backend.activeStoryBucket;
        if (b && b.id && storyViewerSheet.bucketId.length > 0 && b.id !== storyViewerSheet.bucketId) {
            return;
        }
        if (b) {
            if (b.owner_name && b.owner_name.length > 0) {
                storyViewerSheet.ownerName = b.owner_name;
            }
            if (b.owner_id && b.owner_id.length > 0) {
                storyViewerSheet.ownerId = b.owner_id;
            }
            if (b.avatar_url && b.avatar_url.length > 0) {
                storyViewerSheet.avatarUrl = b.avatar_url;
            }
        }
        var list = backend.activeStoryCards;
        storyViewerSheet.cards = list ? list : [];
        if (storyViewerSheet.cardIndex >= storyViewerSheet.cards.length) {
            storyViewerSheet.cardIndex = Math.max(0, storyViewerSheet.cards.length - 1);
        }
        storyViewerSheet.applyCurrentCard();
    }

    function applyCurrentCard() {
        var list = storyViewerSheet.cards;
        if (!list || list.length === 0) {
            storyViewerSheet.currentMediaType = "photo";
            storyViewerSheet.currentImageUrl = "";
            storyViewerSheet.currentVideoUrl = "";
            storyViewerSheet.currentHasVideo = false;
            storyViewerSheet.currentCaption = "";
            storyViewerSheet.currentBgColor = "#1877F2";
            storyViewerSheet.currentTimeText = "";
            storyViewerSheet.stopVideo();
            return;
        }
        var c = list[storyViewerSheet.cardIndex];
        if (!c) {
            return;
        }
        storyViewerSheet.currentMediaType = c.media_type ? c.media_type : "photo";
        storyViewerSheet.currentImageUrl = c.image_url ? c.image_url : "";
        storyViewerSheet.currentVideoUrl = c.video_url ? c.video_url : "";
        storyViewerSheet.currentHasVideo = !!c.has_video;
        storyViewerSheet.currentCaption = c.caption ? c.caption : "";
        storyViewerSheet.currentBgColor = (c.bg_color && c.bg_color.length > 0) ? c.bg_color : "#1877F2";
        storyViewerSheet.currentTimeText = c.time_text ? c.time_text : "";
        if (c.owner_id && c.owner_id.length > 0 && storyViewerSheet.ownerId.length === 0) {
            storyViewerSheet.ownerId = c.owner_id;
        }
        if (storyViewerSheet.currentMediaType === "video" || storyViewerSheet.currentHasVideo) {
            storyProgressTimer.stop();
            if (storyViewerSheet.currentVideoUrl.length > 0) {
                if (storyViewerSheet.activeVideoPlayedUrl !== storyViewerSheet.currentVideoUrl) {
                    storyPlayer.stop();
                    storyPlayer.reset();
                    storyViewerSheet.videoErrorText = "";
                    storyViewerSheet.videoRatio = 16.0 / 9.0;
                    storyViewerSheet.cardProgress = 0.0;
                    storyPlayer.sourceUrl = storyViewerSheet.currentVideoUrl;
                    if (storyPlayer.play() != MediaError.None) {
                        storyViewerSheet.videoErrorText = "Video error (" + storyPlayer.mediaError + ")";
                    } else {
                        storyViewerSheet.activeVideoPlayedUrl = storyViewerSheet.currentVideoUrl;
                    }
                }
            } else {
                storyViewerSheet.stopVideo();
                if (c.id && storyViewerSheet.requestedVideoCardId !== c.id && !backend.storyMediaLoading) {
                    storyViewerSheet.requestedVideoCardId = c.id;
                    backend.fetchStoryCardMedia(storyViewerSheet.bucketId, c.id);
                }
            }
        } else {
            storyViewerSheet.stopVideo();
            if (storyViewerSheet.currentImageUrl.length === 0 && c.id && storyViewerSheet.currentMediaType === "photo" && storyViewerSheet.requestedVideoCardId !== c.id && !backend.storyMediaLoading) {
                storyViewerSheet.requestedVideoCardId = c.id;
                backend.fetchStoryCardMedia(storyViewerSheet.bucketId, c.id);
            } else {
                storyViewerSheet.cardProgress = 0.0;
                storyProgressTimer.start();
            }
        }
    }

    function stepBucket(delta) {
        var list = storyViewerSheet.bucketList;
        if (!list || list.length <= 1) {
            return false;
        }
        var nextB = storyViewerSheet.bucketIndex + delta;
        if (nextB < 0 || nextB >= list.length) {
            return false;
        }
        storyViewerSheet.bucketIndex = nextB;
        var b = list[nextB];
        storyViewerSheet.openBucket(b.id, b.owner_id, b.owner_name, b.avatar_url);
        return true;
    }

    function stepCard(delta) {
        var list = storyViewerSheet.cards;
        if (!list || list.length === 0) {
            if (delta > 0 && storyViewerSheet.stepBucket(1)) {
                return;
            }
            if (delta < 0 && storyViewerSheet.stepBucket(-1)) {
                return;
            }
            if (delta > 0) {
                storyViewerSheet.close();
            }
            return;
        }
        var next = storyViewerSheet.cardIndex + delta;
        if (next < 0) {
            if (!storyViewerSheet.stepBucket(-1)) {
                storyViewerSheet.cardIndex = 0;
                storyViewerSheet.cardProgress = 0.0;
                storyViewerSheet.applyCurrentCard();
            }
            return;
        } else if (next >= list.length) {
            if (!storyViewerSheet.stepBucket(1)) {
                storyViewerSheet.close();
            }
            return;
        }
        if (next !== storyViewerSheet.cardIndex) {
            storyViewerSheet.cardIndex = next;
            storyViewerSheet.requestedVideoCardId = "";
            storyViewerSheet.applyCurrentCard();
        }
    }

    function sendReply() {
        var txt = storyReplyField.text.trim();
        if (txt.length === 0 || storyViewerSheet.ownerId.length === 0) {
            return;
        }
        backend.sendQuickReply(storyViewerSheet.ownerId, txt);
        storyReplyField.text = "";
        storyReplyField.loseFocus();
    }

    onClosed: {
        backend.activeStoryChanged.disconnect(storyViewerSheet.syncCards);
        storyViewerSheet.stopVideo();
        storyViewerSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: (storyViewerSheet.ownerName.length > 0 ? storyViewerSheet.ownerName : backend.i18n.storiesFilter)
                + (storyViewerSheet.cards.length > 0 ? (" (" + (storyViewerSheet.cardIndex + 1) + "/" + storyViewerSheet.cards.length + ")") : "")
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: {
                    storyViewerSheet.close();
                }
            }
            acceptAction: ActionItem {
                title: backend.i18n.refresh
                enabled: !backend.storyBucketLoading
                onTriggered: {
                    storyViewerSheet.requestedVideoCardId = "";
                    backend.openStoryBucket(storyViewerSheet.bucketId, true);
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.Black
            layout: StackLayout {
                orientation: LayoutOrientation.TopToBottom
            }

            // White live progress bar & timestamp header
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(1.5)
                rightPadding: ui.du(1.5)
                topPadding: ui.du(1.0)
                bottomPadding: ui.du(0.6)
                background: Color.Black
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.du(0.32)
                    background: Color.create("#3A3D42")
                    layout: DockLayout {}
                    Container {
                        horizontalAlignment: HorizontalAlignment.Left
                        verticalAlignment: VerticalAlignment.Fill
                        preferredWidth: storyViewerSheet.cards.length > 0
                            ? (storyViewerArea.layoutFrame.width > 0
                                ? Math.max(0, (storyViewerArea.layoutFrame.width - ui.du(3.0)) * Math.min(1.0, (storyViewerSheet.cardIndex + storyViewerSheet.cardProgress) / storyViewerSheet.cards.length))
                                : 0)
                            : 0
                        background: Color.White
                    }
                }
                Container {
                    visible: storyViewerSheet.currentTimeText.length > 0 || storyViewerSheet.currentMediaType === "video" || storyViewerSheet.currentHasVideo
                    topPadding: ui.du(0.45)
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: DockLayout {}
                    Label {
                        text: storyViewerSheet.currentTimeText
                        horizontalAlignment: HorizontalAlignment.Left
                        textStyle {
                            fontSize: FontSize.XXSmall
                            color: Color.create("#D4D4D8")
                        }
                    }
                    Label {
                        visible: storyViewerSheet.currentMediaType === "video" || storyViewerSheet.currentHasVideo
                        text: backend.storyMediaLoading ? "Loading video..." : "VIDEO"
                        horizontalAlignment: HorizontalAlignment.Right
                        textStyle {
                            fontSize: FontSize.XXSmall
                            fontWeight: FontWeight.Bold
                            color: Color.create("#E4E4E7")
                        }
                    }
                }
            }

            // Main Story Viewport
            Container {
                id: storyViewport
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                horizontalAlignment: HorizontalAlignment.Fill
                background: storyViewerSheet.currentMediaType === "text"
                    ? Color.create(storyViewerSheet.currentBgColor)
                    : Color.Black
                clipContentToBounds: true
                layout: DockLayout {}
                attachedObjects: [
                    LayoutUpdateHandler {
                        id: storyViewerArea
                    }
                ]

                // Photo or video poster image (stays visible until video surface binds)
                ImageView {
                    visible: storyViewerSheet.currentImageUrl.length > 0
                        && (storyViewerSheet.activeVideoPlayedUrl.length === 0 || !storyVideoSurface.boundToWindow)
                    imageSource: storyViewerSheet.currentImageUrl
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }

                // Progressive MP4 video surface (bound via windowId + windowGroupId)
                ForeignWindowControl {
                    id: storyVideoSurface
                    property real areaW: storyViewerArea.layoutFrame.width > 0 ? storyViewerArea.layoutFrame.width : 720
                    property real areaH: storyViewerArea.layoutFrame.height > 0 ? storyViewerArea.layoutFrame.height : 500
                    property real fitW: Math.min(areaW, areaH / storyViewerSheet.videoRatio)
                    windowId: "messengerxStoryVideoSurface"
                    visible: storyViewerSheet.activeVideoPlayedUrl.length > 0 && boundToWindow
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    preferredWidth: fitW
                    preferredHeight: fitW * storyViewerSheet.videoRatio
                    updatedProperties: WindowProperty.Size | WindowProperty.Position | WindowProperty.Visible
                }

                // Video playback error banner if codec fails
                Container {
                    visible: storyViewerSheet.videoErrorText.length > 0
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    background: Color.create("#CC111111")
                    leftPadding: ui.du(2.0)
                    rightPadding: ui.du(2.0)
                    topPadding: ui.du(1.0)
                    bottomPadding: ui.du(1.0)
                    Label {
                        text: storyViewerSheet.videoErrorText
                        multiline: true
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.White
                            textAlign: TextAlign.Center
                        }
                    }
                }

                // Text-only Story card
                Container {
                    visible: storyViewerSheet.currentMediaType === "text" && storyViewerSheet.currentImageUrl.length === 0
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Center
                    leftPadding: ui.du(3.2)
                    rightPadding: ui.du(3.2)
                    Label {
                        text: storyViewerSheet.currentCaption.length > 0 ? storyViewerSheet.currentCaption : backend.i18n.storiesFilter
                        multiline: true
                        horizontalAlignment: HorizontalAlignment.Center
                        textStyle {
                            fontSize: FontSize.XLarge
                            fontWeight: FontWeight.Bold
                            color: Color.White
                            textAlign: TextAlign.Center
                        }
                    }
                }

                // Loading spinner
                Container {
                    visible: backend.storyBucketLoading || backend.storyMediaLoading
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    ActivityIndicator {
                        running: backend.storyBucketLoading || backend.storyMediaLoading
                        preferredWidth: ui.du(8)
                        preferredHeight: ui.du(8)
                        horizontalAlignment: HorizontalAlignment.Center
                    }
                }

                // Empty fallback
                Label {
                    visible: !backend.storyBucketLoading && storyViewerSheet.cards.length === 0
                    text: backend.i18n.noStories
                    multiline: true
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Medium
                        color: Color.create("#A1A1AA")
                        textAlign: TextAlign.Center
                    }
                }

                // Caption overlay for photo/video stories
                Container {
                    visible: storyViewerSheet.currentCaption.length > 0 && storyViewerSheet.currentMediaType !== "text"
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Bottom
                    background: Color.create("#AA000000")
                    leftPadding: ui.du(2.0)
                    rightPadding: ui.du(2.0)
                    topPadding: ui.du(1.0)
                    bottomPadding: ui.du(1.0)
                    Label {
                        text: storyViewerSheet.currentCaption
                        multiline: true
                        horizontalAlignment: HorizontalAlignment.Fill
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.White
                        }
                    }
                }

                // Left / Right tap zones to step stories
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                    Container {
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        verticalAlignment: VerticalAlignment.Fill
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    storyViewerSheet.stepCard(-1);
                                }
                            }
                        ]
                    }
                    Container {
                        layoutProperties: StackLayoutProperties { spaceQuota: 2 }
                        verticalAlignment: VerticalAlignment.Fill
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    storyViewerSheet.stepCard(1);
                                }
                            }
                        ]
                    }
                }
            }

            // Bottom Navigation & Quick Reply Bar
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create("#111214")
                leftPadding: ui.du(1.2)
                rightPadding: ui.du(1.2)
                topPadding: ui.du(0.8)
                bottomPadding: ui.du(0.8)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Button {
                    text: "<"
                    maxWidth: ui.du(6.5)
                    enabled: storyViewerSheet.cardIndex > 0 || storyViewerSheet.bucketIndex > 0
                    verticalAlignment: VerticalAlignment.Center
                    onClicked: {
                        storyViewerSheet.stepCard(-1);
                    }
                }

                TextField {
                    id: storyReplyField
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    leftMargin: ui.du(0.8)
                    rightMargin: ui.du(0.8)
                    hintText: backend.i18n.replyStoryHint
                    enabled: storyViewerSheet.ownerId.length > 0
                    input.submitKey: SubmitKey.Send
                    onFocusedChanged: {
                        storyViewerSheet.replyFocused = focused;
                    }
                    input.onSubmitted: {
                        storyViewerSheet.sendReply();
                    }
                }

                Button {
                    text: ">"
                    maxWidth: ui.du(6.5)
                    enabled: storyViewerSheet.cards.length > 0 || (storyViewerSheet.bucketIndex + 1 < storyViewerSheet.bucketList.length)
                    verticalAlignment: VerticalAlignment.Center
                    onClicked: {
                        if (storyReplyField.text.trim().length > 0) {
                            storyViewerSheet.sendReply();
                        } else {
                            storyViewerSheet.stepCard(1);
                        }
                    }
                }
            }
        }
    }

    attachedObjects: [
        QTimer {
            id: storyProgressTimer
            interval: 80
            singleShot: false
            onTimeout: {
                if (storyViewerSheet.replyFocused || backend.storyBucketLoading || backend.storyMediaLoading) {
                    return;
                }
                if (storyViewerSheet.cards.length === 0) {
                    storyProgressTimer.stop();
                    return;
                }
                var nextP = storyViewerSheet.cardProgress + (80.0 / 6000.0);
                if (nextP >= 1.0) {
                    storyViewerSheet.cardProgress = 1.0;
                    storyProgressTimer.stop();
                    storyViewerSheet.stepCard(1);
                } else {
                    storyViewerSheet.cardProgress = nextP;
                }
            }
        },
        MediaPlayer {
            id: storyPlayer
            videoOutput: VideoOutput.PrimaryDisplay
            windowId: storyVideoSurface.windowId
            windowGroupId: storyVideoSurface.windowGroup
            onVideoDimensionsChanged: {
                if (videoDimensions.width > 0 && videoDimensions.height > 0) {
                    storyViewerSheet.videoRatio = videoDimensions.height / videoDimensions.width;
                }
            }
            onPositionChanged: {
                if (duration > 0) {
                    storyViewerSheet.cardProgress = Math.min(1.0, Math.max(0.0, position / duration));
                }
            }
            onError: {
                storyViewerSheet.videoErrorText = "Video error (" + mediaError + ")";
            }
            onPlaybackCompleted: {
                storyViewerSheet.cardProgress = 1.0;
                storyViewerSheet.stepCard(1);
            }
        }
    ]
}
