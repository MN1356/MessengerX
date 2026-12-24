import bb.cascades 1.4
import bb.multimedia 1.0

Sheet {
    id: videoPlayerSheet
    peekEnabled: false
    property string videoPath: ""
    property string videoName: ""
    property string videoMime: ""
    property string errorText: ""
    property bool userSeeking: false
    property real videoRatio: 9.0 / 16.0
    property int scaleMode: 0
    property double playbackSpeed: 1.0
    property bool quickSettingsOpen: false

    function applySpeed(rate) {
        videoPlayerSheet.playbackSpeed = rate;
        if (typeof player.setSpeed === "function") {
            player.setSpeed(rate);
        }
    }

    function applyScaleMode(mode) {
        videoPlayerSheet.scaleMode = mode;
    }

    function setVideo(path, name, mime) {
        var raw = path ? ("" + path).trim() : "";
        var uri = raw.indexOf("file://") === 0 ? raw : ("file://" + raw);
        videoPlayerSheet.videoPath = raw;
        videoPlayerSheet.videoName = name ? ("" + name) : "";
        videoPlayerSheet.videoMime = mime ? ("" + mime) : "";
        videoPlayerSheet.errorText = "";
        videoPlayerSheet.userSeeking = false;
        videoPlayerSheet.videoRatio = 9.0 / 16.0;
        videoPlayerSheet.scaleMode = 0;
        videoPlayerSheet.playbackSpeed = 1.0;
        videoPlayerSheet.quickSettingsOpen = false;
        player.stop();
        player.reset();
        player.sourceUrl = uri;
        if (player.play() != MediaError.None) {
            videoPlayerSheet.errorText = "Playback error (" + player.mediaError + ")";
        } else if (typeof player.setSpeed === "function") {
            player.setSpeed(videoPlayerSheet.playbackSpeed);
        }
    }

    function formatMs(ms) {
        var total = Math.floor((ms || 0) / 1000);
        if (total < 0) {
            total = 0;
        }
        var m = Math.floor(total / 60);
        var s = total % 60;
        return m + ":" + (s < 10 ? "0" : "") + s;
    }

    onClosed: {
        player.stop();
        player.reset();
        videoPlayerSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: "Video"
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: {
                    player.stop();
                    player.reset();
                    videoPlayerSheet.close();
                }
            }
            acceptAction: ActionItem {
                title: backend.i18n.open
                enabled: videoPlayerSheet.videoPath.length > 0
                onTriggered: {
                    player.stop();
                    player.reset();
                    backend.openFile(videoPlayerSheet.videoPath, videoPlayerSheet.videoName, videoPlayerSheet.videoMime);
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

            Container {
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.Black
                clipContentToBounds: true
                layout: DockLayout {
                }
                attachedObjects: [
                    LayoutUpdateHandler {
                        id: videoArea
                    }
                ]

                ForeignWindowControl {
                    id: fwcVideoSurface
                    property real areaW: videoArea.layoutFrame.width > 0 ? videoArea.layoutFrame.width : 720
                    property real areaH: videoArea.layoutFrame.height > 0 ? videoArea.layoutFrame.height : 500
                    property real fitW: Math.min(areaW, areaH / videoPlayerSheet.videoRatio)
                    property real fillW: Math.max(areaW, areaH / videoPlayerSheet.videoRatio)
                    windowId: "messengerxVideoSurface"
                    visible: boundToWindow
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    preferredWidth: videoPlayerSheet.scaleMode === 2 ? areaW : (videoPlayerSheet.scaleMode === 1 ? fillW : fitW)
                    preferredHeight: videoPlayerSheet.scaleMode === 2 ? areaH : (videoPlayerSheet.scaleMode === 1 ? fillW * videoPlayerSheet.videoRatio : fitW * videoPlayerSheet.videoRatio)
                    updatedProperties: WindowProperty.Size | WindowProperty.Position | WindowProperty.Visible
                }

                ActivityIndicator {
                    running: videoPlayerSheet.errorText.length == 0 && (player.mediaState == MediaState.Prepared || player.bufferStatus == BufferStatus.Buffering || (player.mediaState == MediaState.Started && !fwcVideoSurface.boundToWindow))
                    visible: running
                    preferredWidth: ui.du(7.0)
                    preferredHeight: ui.du(7.0)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    visible: videoPlayerSheet.errorText.length > 0
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    leftPadding: ui.du(2.4)
                    rightPadding: ui.du(2.4)
                    topPadding: ui.du(1.4)
                    bottomPadding: ui.du(1.4)
                    background: Color.create("#CC111111")
                    Label {
                        text: videoPlayerSheet.errorText
                        multiline: true
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.White
                            textAlign: TextAlign.Center
                        }
                    }
                }

                Container {
                    visible: videoPlayerSheet.quickSettingsOpen
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                videoPlayerSheet.quickSettingsOpen = false;
                            }
                        }
                    ]
                }

                Container {
                    visible: videoPlayerSheet.quickSettingsOpen
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Bottom
                    background: Color.create("#E6161618")
                    leftPadding: ui.du(1.6)
                    rightPadding: ui.du(1.6)
                    topPadding: ui.du(1.4)
                    bottomPadding: ui.du(1.4)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    Label {
                        text: backend.i18n.videoSpeed
                        bottomMargin: ui.du(0.6)
                        textStyle {
                            fontSize: FontSize.XSmall
                            color: Color.create("#B0B3B8")
                        }
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        bottomMargin: ui.du(1.2)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            rightMargin: ui.du(0.6)
                            background: Color.create(videoPlayerSheet.playbackSpeed === 0.5 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applySpeed(0.5); } }
                            ]
                            Label {
                                text: "0.5x"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            rightMargin: ui.du(0.6)
                            background: Color.create(videoPlayerSheet.playbackSpeed === 1.0 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applySpeed(1.0); } }
                            ]
                            Label {
                                text: "1x"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            rightMargin: ui.du(0.6)
                            background: Color.create(videoPlayerSheet.playbackSpeed === 1.25 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applySpeed(1.25); } }
                            ]
                            Label {
                                text: "1.25x"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            rightMargin: ui.du(0.6)
                            background: Color.create(videoPlayerSheet.playbackSpeed === 1.5 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applySpeed(1.5); } }
                            ]
                            Label {
                                text: "1.5x"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            background: Color.create(videoPlayerSheet.playbackSpeed === 2.0 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applySpeed(2.0); } }
                            ]
                            Label {
                                text: "2x"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }
                    }

                    Label {
                        text: backend.i18n.videoAspectRatio
                        bottomMargin: ui.du(0.6)
                        textStyle {
                            fontSize: FontSize.XSmall
                            color: Color.create("#B0B3B8")
                        }
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            rightMargin: ui.du(0.6)
                            background: Color.create(videoPlayerSheet.scaleMode === 0 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applyScaleMode(0); } }
                            ]
                            Label {
                                text: backend.i18n.videoFit
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            rightMargin: ui.du(0.6)
                            background: Color.create(videoPlayerSheet.scaleMode === 1 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applyScaleMode(1); } }
                            ]
                            Label {
                                text: backend.i18n.videoFill
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            preferredHeight: ui.du(4.6)
                            background: Color.create(videoPlayerSheet.scaleMode === 2 ? "#0084FF" : "#2A2A2E")
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler { onTapped: { videoPlayerSheet.applyScaleMode(2); } }
                            ]
                            Label {
                                text: backend.i18n.videoStretch
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle { fontSize: FontSize.XSmall; color: Color.White }
                            }
                        }
                    }
                }
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create("#111111")
                leftPadding: ui.du(1.2)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(0.8)
                bottomPadding: ui.du(0.8)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Button {
                    preferredWidth: ui.du(8.5)
                    verticalAlignment: VerticalAlignment.Center
                    text: player.mediaState == MediaState.Started ? "||" : "\u25B6"
                    focusPolicy: FocusPolicy.None
                    onClicked: {
                        if (player.mediaState == MediaState.Started) {
                            player.pause();
                        } else {
                            videoPlayerSheet.errorText = "";
                            if (player.play() != MediaError.None) {
                                videoPlayerSheet.errorText = "Playback error (" + player.mediaError + ")";
                            }
                        }
                    }
                }

                Container {
                    preferredWidth: ui.du(6.4)
                    preferredHeight: ui.du(6.4)
                    leftMargin: ui.du(0.6)
                    rightMargin: ui.du(0.4)
                    verticalAlignment: VerticalAlignment.Center
                    layout: DockLayout {
                    }
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                videoPlayerSheet.quickSettingsOpen = !videoPlayerSheet.quickSettingsOpen;
                            }
                        }
                    ]
                    ImageView {
                        imageSource: "asset:///icons/ic_settings.png"
                        filterColor: Color.create(videoPlayerSheet.quickSettingsOpen ? "#0084FF" : "#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(3.8)
                        preferredHeight: ui.du(3.8)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }

                Slider {
                    id: seekSlider
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    verticalAlignment: VerticalAlignment.Center
                    leftMargin: ui.du(0.8)
                    rightMargin: ui.du(0.8)
                    fromValue: 0
                    toValue: player.duration > 0 ? player.duration : 1
                    enabled: player.duration > 0 && player.seekable
                    onTouch: {
                        if (event.touchType == TouchType.Down) {
                            videoPlayerSheet.userSeeking = true;
                        } else if (event.touchType == TouchType.Up || event.touchType == TouchType.Cancel) {
                            videoPlayerSheet.userSeeking = false;
                            player.seekTime(Math.round(seekSlider.immediateValue));
                        }
                    }
                }

                Label {
                    verticalAlignment: VerticalAlignment.Center
                    text: videoPlayerSheet.formatMs(player.position) + " / " + videoPlayerSheet.formatMs(player.duration)
                    textStyle {
                        fontSize: FontSize.XSmall
                        color: Color.White
                    }
                }
            }
        }
    }

    attachedObjects: [
        MediaPlayer {
            id: player
            videoOutput: VideoOutput.PrimaryDisplay
            windowId: fwcVideoSurface.windowId
            windowGroupId: fwcVideoSurface.windowGroup
            onVideoDimensionsChanged: {
                if (videoDimensions.width > 0 && videoDimensions.height > 0) {
                    videoPlayerSheet.videoRatio = videoDimensions.height / videoDimensions.width;
                }
            }
            onMediaStateChanged: {
                if (mediaState == MediaState.Started && videoPlayerSheet.playbackSpeed != 1.0 && typeof player.setSpeed === "function") {
                    player.setSpeed(videoPlayerSheet.playbackSpeed);
                }
            }
            onPositionChanged: {
                if (!videoPlayerSheet.userSeeking) {
                    seekSlider.value = position;
                }
            }
            onError: {
                videoPlayerSheet.errorText = "Playback error (" + mediaError + ")";
            }
        }
    ]
}