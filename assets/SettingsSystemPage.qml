import bb.cascades 1.4
import bb.system 1.2

Page {
    id: systemPage
    property variant sheet

    titleBar: TitleBar {
        title: backend.i18n.secSystem
    }

    onCreationCompleted: {
        backend.refreshCacheStats();
        memoryPatch.refreshStatus();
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
                    iconSource: "asset:///icons/ic_settings.png"
                    title: backend.i18n.headlessPatchTitle
                    description: memoryPatch.busy
                        ? backend.i18n.headlessPatchInstalling
                        : (memoryPatch.headline.length > 0
                            ? memoryPatch.headline
                            : ((memoryPatch.installed
                                ? backend.i18n.headlessPatchInstalled
                                : (memoryPatch.rootAvailable
                                    ? backend.i18n.headlessPatchStock
                                    : backend.i18n.headlessPatchNoRoot))
                                + (memoryPatch.headlessLimitMiB > 0 ? (" · " + memoryPatch.headlessLimitMiB + " MiB") : "")))
                    rowEnabled: !memoryPatch.busy
                    onClicked: {
                        if (!memoryPatch.busy) {
                            memoryPatch.install();
                        }
                    }
                }

                Container {
                    visible: memoryPatch.installed && memoryPatch.rootAvailable && !memoryPatch.busy
                    horizontalAlignment: HorizontalAlignment.Fill
                    topPadding: ui.du(1.0)
                    bottomPadding: ui.du(1.0)
                    leftPadding: ui.du(2.4)
                    rightPadding: ui.du(2.4)
                    Button {
                        text: backend.i18n.closeToApply
                        horizontalAlignment: HorizontalAlignment.Fill
                        onClicked: {
                            memoryPatch.closeAll();
                        }
                    }
                }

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
                        fontSize: FontSize.XSmall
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
        }
    }

    attachedObjects: [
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