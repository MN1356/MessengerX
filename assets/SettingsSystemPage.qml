import bb.cascades 1.4
import bb.system 1.2
import Messenger 1.0

Page {
    id: systemPage
    property variant sheet
    property bool showInstallPatch: !memoryPatch.busy && !memoryPatch.installed && !memoryPatch.active
    property bool canInstallPatch: showInstallPatch && memoryPatch.rootAvailable
    property bool canCloseForPatch: !memoryPatch.busy && memoryPatch.installed && !memoryPatch.active

    function patchStatusText() {
        if (memoryPatch.busy)
            return backend.i18n.headlessPatchInstalling;
        if (memoryPatch.active)
            return backend.i18n.headlessPatchActive;
        if (memoryPatch.installed)
            return backend.i18n.headlessPatchInstalled;
        return backend.i18n.headlessPatchStock;
    }

    titleBar: TitleBar {
        title: backend.i18n.secSystem
    }

    onCreationCompleted: {
        backend.refreshCacheStats();
        memoryPatch.refreshStatus();
        patchStatusTimer.start();
    }

    function cleanup() {
        patchStatusTimer.stop();
    }

    ScrollView {
        scrollRole: ScrollRole.Main
        scrollViewProperties.scrollMode: ScrollMode.Vertical
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.pageBg)
            bottomPadding: ui.du(2.5)

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                topMargin: ui.du(0.8)
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                SettingsRow {
                    iconSource: "asset:///icons/ic_logs.png"
                    title: backend.i18n.diagnosticsLogs
                    description: backend.i18n.diagnosticsLogsDesc
                    showChevron: true
                    onClicked: {
                        if (systemPage.sheet) {
                            systemPage.sheet.close();
                            systemPage.sheet.openLogsRequested();
                        }
                    }
                }

                SettingsRow {
                    iconSource: "asset:///icons/ic_copy.png"
                    title: backend.i18n.exportLogs
                    description: "Documents/MessengerX_export_*.log"
                    onClicked: {
                        backend.exportCombinedLogs();
                    }
                }

                SettingsRow {
                    iconSource: "asset:///icons/ic_unsend.png"
                    title: backend.i18n.mediaCache
                    description: (backend.cacheSizeText.length > 0 ? backend.cacheSizeText : "0 B") + " · " + backend.i18n.tapToClear
                    showDivider: false
                    onClicked: {
                        clearCacheDialog.open();
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(1.5)
                bottomPadding: ui.du(1.5)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                Label {
                    text: backend.i18n.headlessPatchTitle
                    multiline: true
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent
                        color: Color.create(backend.primaryText)
                    }
                }

                Label {
                    text: memoryPatch.headlessLimitMiB > 0
                        ? backend.i18n.headlessPatchCurrentLimit.replace("%1", memoryPatch.headlessLimitMiB)
                        : backend.i18n.headlessPatchLimitUnknown
                    multiline: true
                    topMargin: ui.du(0.25)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.8
                        color: Color.create(backend.primaryText)
                    }
                }

                Label {
                    text: systemPage.patchStatusText()
                    multiline: true
                    topMargin: ui.du(0.2)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.secondaryText)
                    }
                }

                Label {
                    visible: !memoryPatch.busy && memoryPatch.errorKey.length > 0
                    text: backend.i18n[memoryPatch.errorKey] || ""
                    textFormat: TextFormat.Plain
                    multiline: true
                    topMargin: ui.du(0.5)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.lightMode ? "#B42333" : "#E15759")
                    }
                }

                ActivityIndicator {
                    visible: memoryPatch.busy
                    running: memoryPatch.busy
                    horizontalAlignment: HorizontalAlignment.Center
                }

                Button {
                    visible: systemPage.showInstallPatch
                    enabled: systemPage.canInstallPatch
                    text: systemPage.canInstallPatch && memoryPatch.errorKey.length > 0
                        ? backend.i18n.retry : backend.i18n.headlessPatchInstall
                    horizontalAlignment: HorizontalAlignment.Fill
                    topMargin: ui.du(1.0)
                    appearance: ControlAppearance.Primary
                    onClicked: installPatchDialog.show()
                }

                Label {
                    visible: systemPage.showInstallPatch && !memoryPatch.rootAvailable
                    text: backend.i18n.headlessPatchNoRoot
                    multiline: true
                    topMargin: ui.du(0.4)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.secondaryText)
                    }
                }

                Button {
                    visible: systemPage.canCloseForPatch
                    text: backend.i18n.headlessPatchCloseApp
                    horizontalAlignment: HorizontalAlignment.Fill
                    topMargin: ui.du(1.0)
                    onClicked: closeForPatchDialog.show()
                }
            }

            SettingsSectionDivider {}

            SettingsRow {
                iconSource: "asset:///icons/ic_refresh.png"
                title: backend.i18n.checkUpdates
                description: backend.updateStatusText.length > 0
                    ? backend.updateStatusText
                    : (backend.i18n.checkUpdatesDesc + " (v" + backend.appVersion + ")")
                rowEnabled: !backend.updateChecking
                showDivider: false
                onClicked: {
                    if (!backend.updateChecking) {
                        backend.checkForUpdates(true);
                    }
                }
            }

            Container {
                visible: backend.updateAvailable || backend.updateDownloadedPath.length > 0
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(0.8)
                bottomPadding: ui.du(1.4)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    bottomMargin: ui.du(1.0)
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }

                Container {
                    id: releaseNotes
                    property bool showNotes: (backend.updateAvailable || backend.updateDownloadedPath.length > 0)
                        && backend.updateChangelogHtml.length > 0
                    visible: showNotes
                    horizontalAlignment: HorizontalAlignment.Fill
                    bottomMargin: ui.du(1.0)
                    onCreationCompleted: loadNotes()
                    onShowNotesChanged: loadNotes()

                    function loadNotes() {
                        if (showNotes && releaseNotesDef && count() === 0) {
                            releaseNotes.add(releaseNotesDef.createObject());
                        }
                    }

                    attachedObjects: [
                        ComponentDefinition {
                            id: releaseNotesDef
                            WebView {
                                id: notesView
                                property int contentWidth: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                settings.javaScriptEnabled: false
                                settings.imageDownloadingEnabled: false
                                settings.cookiesEnabled: false
                                settings.devicePixelRatio: 1.0
                                settings.textAutosizingEnabled: false
                                settings.background: Color.create(backend.pageBg)
                                openLinkInNewTabAction.enabled: false
                                html: contentWidth > 0 ? "<!doctype html><html><head><meta charset='utf-8'>"
                                      + "<meta name='viewport' content='width=device-width, initial-scale=1'>"
                                      + "<style>body{margin:0;max-width:" + contentWidth + "px;background:" + backend.pageBg
                                      + ";color:" + backend.secondaryText + ";font:"
                                      + Math.round(ui.du(2.6) * backend.menuFontPercent / 100)
                                      + "px/1.4 sans-serif;word-wrap:break-word}"
                                      + "h1,h2,h3,h4,h5,h6,strong{color:" + backend.primaryText + "}"
                                      + "ul,ol{padding-left:1.45em}li+li{margin-top:.4em}"
                                      + "pre{white-space:pre-wrap}a{color:" + backend.incomingLinkColor + "}"
                                      + "body>:first-child{margin-top:0}"
                                      + "</style></head><body>" + backend.updateChangelogHtml + "</body></html>" : ""
                                attachedObjects: [
                                    LayoutUpdateHandler {
                                        onLayoutFrameChanged: notesView.contentWidth = Math.floor(layoutFrame.width)
                                    }
                                ]
                                onNavigationRequested: {
                                    if (request.navigationType === WebNavigationType.LinkClicked) {
                                        request.action = WebNavigationRequestAction.Ignore;
                                        backend.openUrl(request.url.toString());
                                    }
                                }
                            }
                        }
                    ]
                }

                Label {
                    visible: backend.updateChangelog.length > 0 && backend.updateChangelogHtml.length === 0
                    text: backend.updateChangelog
                    textFormat: TextFormat.Plain
                    multiline: true
                    horizontalAlignment: HorizontalAlignment.Fill
                    bottomMargin: ui.du(1.0)
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.secondaryText)
                    }
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }

                    Button {
                        text: backend.updateDownloading
                            ? (backend.i18n.updateDownloading + " " + backend.updateProgress + "%")
                            : backend.i18n.updateDownload
                        enabled: !backend.updateDownloading && backend.updateDownloadedPath.length === 0
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        onClicked: {
                            backend.downloadUpdate();
                        }
                    }

                    Container {
                        visible: backend.updateReleaseUrl.length > 0
                        leftPadding: ui.du(1.0)
                        Button {
                            text: backend.i18n.updateOpenRelease
                            onClicked: {
                                backend.openUrl(backend.updateReleaseUrl);
                            }
                        }
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.6)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.giphyApiKey
                    multiline: true
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent
                        fontWeight: FontWeight.Normal
                        color: Color.create(backend.primaryText)
                    }
                }
                Label {
                    text: backend.i18n.giphyApiKeyDesc
                    multiline: true
                    topMargin: ui.du(0.15)
                    bottomMargin: ui.du(0.9)
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.secondaryText)
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }
                    TextField {
                        id: giphyKeyField
                        text: backend.giphyApiKey
                        hintText: backend.i18n.giphyApiKey
                        inputMode: TextFieldInputMode.Password
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    }
                    Button {
                        leftMargin: ui.du(0.8)
                        text: backend.i18n.save
                        appearance: ControlAppearance.Primary
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            backend.setGiphyApiKey(giphyKeyField.text);
                        }
                    }
                }
            }
        }
    }

    attachedObjects: [
        QTimer {
            id: patchStatusTimer
            interval: 2000
            onTimeout: memoryPatch.refreshStatus()
        },
        SystemDialog {
            id: installPatchDialog
            title: backend.i18n.headlessPatchInstall
            body: backend.i18n.headlessPatchStock
            confirmButton.label: backend.i18n.headlessPatchInstall
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection && systemPage.canInstallPatch)
                    memoryPatch.install();
            }
        },
        SystemDialog {
            id: closeForPatchDialog
            title: backend.i18n.headlessPatchCloseApp
            body: backend.i18n.headlessPatchClosePrompt
            confirmButton.label: backend.i18n.close
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection)
                    memoryPatch.closeApp();
            }
        },
        Dialog {
            id: clearCacheDialog
            property bool confirmed: false
            onClosed: {
                if (confirmed) {
                    confirmed = false;
                    backend.clearMediaCache();
                }
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create("#99000000")
                leftPadding: ui.du(3)
                rightPadding: ui.du(3)
                layout: DockLayout {}

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Center
                    background: Color.create(backend.dividerColor)
                    leftPadding: ui.px(1)
                    rightPadding: ui.px(1)
                    topPadding: ui.px(1)
                    bottomPadding: ui.px(1)

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        background: Color.create(backend.pageBg)
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.4)
                        bottomPadding: ui.du(2.4)

                        Label {
                            text: backend.i18n.mediaCache
                            multiline: true
                            textStyle {
                                fontSize: FontSize.PercentageValue
                                fontSizeValue: backend.menuFontPercent * 1.1
                                color: Color.create(backend.primaryText)
                            }
                        }
                        Label {
                            text: backend.i18n.clearCacheConfirm
                            multiline: true
                            bottomMargin: ui.du(2)
                            textStyle {
                                fontSize: FontSize.PercentageValue
                                fontSizeValue: backend.menuFontPercent
                                color: Color.create(backend.secondaryText)
                            }
                        }
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }
                            Button {
                                text: backend.i18n.cancel
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                onClicked: clearCacheDialog.close()
                            }
                            Button {
                                text: backend.i18n.deleteLabel
                                leftMargin: ui.du(1.0)
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                enabled: !clearCacheDialog.confirmed
                                onClicked: {
                                    clearCacheDialog.confirmed = true;
                                    clearCacheDialog.close();
                                }
                            }
                        }
                    }
                }
            }
        }
    ]
}
