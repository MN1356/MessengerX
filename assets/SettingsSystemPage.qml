import bb.cascades 1.4
import bb.system 1.2
import Messenger 1.0

Page {
    id: systemPage
    property variant sheet
    property bool canInstallPatch: !memoryPatch.busy && memoryPatch.rootAvailable && !memoryPatch.installed && !memoryPatch.active
    property bool canCloseForPatch: !memoryPatch.busy && memoryPatch.installed && !memoryPatch.active

    function patchStatusText() {
        if (memoryPatch.busy)
            return backend.i18n.headlessPatchInstalling;
        if (memoryPatch.active)
            return backend.i18n.headlessPatchActive;
        if (memoryPatch.installed)
            return backend.i18n.headlessPatchInstalled;
        var info = backend.i18n.headlessPatchStock;
        return memoryPatch.rootAvailable ? info : info + "\n" + backend.i18n.headlessPatchNoRoot;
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
                    onClicked: {
                        clearCacheDialog.show();
                    }
                }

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

                Label {
                    visible: backend.updateChangelog.length > 0
                    text: backend.updateChangelog
                    textFormat: TextFormat.Plain
                    multiline: true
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

            SettingsRow {
                iconSource: "asset:///icons/ic_settings.png"
                title: backend.i18n.headlessPatchTitle
                description: systemPage.patchStatusText()
                badgeText: memoryPatch.headlessLimitMiB > 0 ? (memoryPatch.headlessLimitMiB + " MiB") : ""
                showDivider: false
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                visible: memoryPatch.busy || memoryPatch.errorKey.length > 0 || systemPage.canInstallPatch || systemPage.canCloseForPatch
                bottomPadding: ui.du(1.0)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                Label {
                    visible: !memoryPatch.busy && memoryPatch.errorKey.length > 0
                    text: backend.i18n[memoryPatch.errorKey] || ""
                    textFormat: TextFormat.Plain
                    multiline: true
                    textStyle {
                        fontSize: FontSize.Small
                        color: Color.create("#E15759")
                    }
                }

                ActivityIndicator {
                    visible: memoryPatch.busy
                    running: memoryPatch.busy
                    horizontalAlignment: HorizontalAlignment.Center
                }

                Button {
                    visible: systemPage.canInstallPatch
                    text: memoryPatch.errorKey.length > 0 ? backend.i18n.retry : backend.i18n.headlessPatchInstall
                    horizontalAlignment: HorizontalAlignment.Fill
                    onClicked: installPatchDialog.show()
                }

                Button {
                    visible: systemPage.canCloseForPatch
                    text: backend.i18n.headlessPatchCloseApp
                    horizontalAlignment: HorizontalAlignment.Fill
                    onClicked: closeForPatchDialog.show()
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
        SystemDialog {
            id: clearCacheDialog
            title: backend.i18n.mediaCache
            body: backend.i18n.clearCacheConfirm
            confirmButton.label: backend.i18n.deleteLabel
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection) {
                    backend.clearMediaCache();
                }
            }
        }
    ]
}
