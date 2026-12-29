import bb.cascades 1.4

Sheet {
    id: aboutSheet

    property bool creditsExpanded: false
    property bool librariesExpanded: false
    property string pageBackground: backend.lightMode ? "#FFFFFF" : "#000000"
    property string actionColor: backend.lightMode ? "#214EAC" : "#9EC0FF"
    property variant metaCredit: creditParts(backend.i18n.aboutCreditMeta)
    property variant qnxCredit: creditParts(backend.i18n.aboutCreditGoQnx)
    property variant communityCredit: creditParts(backend.i18n.aboutCreditCommunity)

    function creditParts(text) {
        var clean = (text || "").replace(/^[\u2022\-\s]+/, "");
        var separator = clean.search(/[:\uFF1A]/);
        if (separator < 0)
            return [clean, ""];
        return [clean.substring(0, separator).trim(), clean.substring(separator + 1).trim()];
    }

    onClosed: {
        aboutSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: backend.i18n.about
            appearance: TitleBarAppearance.Plain
            scrollBehavior: TitleBarScrollBehavior.Sticky
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: aboutSheet.close()
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(aboutSheet.pageBackground)
            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

            ScrollView {
                scrollRole: ScrollRole.Main
                scrollViewProperties.scrollMode: ScrollMode.Vertical
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    topPadding: ui.du(2.2)
                    bottomPadding: ui.du(3.0)

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftMargin: ui.du(2.4)
                        rightMargin: ui.du(2.4)

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(2.3)
                            bottomPadding: ui.du(2.3)
                            leftPadding: ui.du(1.6)
                            rightPadding: ui.du(1.6)

                            ImageView {
                                imageSource: "asset:///icons/logo.png"
                                preferredWidth: ui.du(10.25)
                                preferredHeight: ui.du(10.25)
                                scalingMethod: ScalingMethod.AspectFit
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Center
                            }

                            Label {
                                text: "MessengerX"
                                topMargin: ui.du(0.6)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    textAlign: TextAlign.Center
                                    fontSize: FontSize.XXLarge
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(backend.primaryText)
                                }
                            }

                            Label {
                                visible: backend.appVersion.length > 0
                                text: backend.i18n.aboutVersionPrefix + backend.appVersion
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    textAlign: TextAlign.Center
                                    fontSize: FontSize.Small
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(aboutSheet.actionColor)
                                }
                            }

                            Label {
                                text: backend.deviceModel.length > 0 ? backend.deviceModel : "BlackBerry 10"
                                topMargin: ui.du(0.25)
                                bottomMargin: 0
                                multiline: true
                                horizontalAlignment: HorizontalAlignment.Fill
                                textFormat: TextFormat.Plain
                                textStyle {
                                    textAlign: TextAlign.Center
                                    fontSize: FontSize.XSmall
                                    color: Color.create(backend.secondaryText)
                                }
                            }
                        }
                    }

                    Label {
                        text: backend.i18n.aboutDesc
                        textFormat: TextFormat.Plain
                        multiline: true
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftMargin: ui.du(2.7)
                        rightMargin: ui.du(2.7)
                        topMargin: ui.du(1.7)
                        bottomMargin: ui.du(1.6)
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.create(backend.primaryText)
                        }
                    }

                    SettingsRow {
                        iconSource: "asset:///icons/ic_refresh.png"
                        title: backend.i18n.checkUpdates
                        rowEnabled: !backend.updateChecking
                        compact: true
                        onClicked: backend.checkForUpdates(true)
                    }

                    Container {
                        visible: backend.updateChecking || backend.updateStatusText.length > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        bottomPadding: ui.du(0.8)
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(0.35)
                            rightPadding: ui.du(0.35)
                            topPadding: ui.du(0.45)
                            bottomPadding: ui.du(0.45)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                            ActivityIndicator {
                                visible: backend.updateChecking
                                running: visible
                                preferredWidth: ui.du(2.5)
                                preferredHeight: ui.du(2.5)
                                rightMargin: ui.du(0.7)
                                verticalAlignment: VerticalAlignment.Center
                            }

                            Label {
                                visible: backend.updateStatusText.length > 0
                                text: backend.updateStatusText
                                textFormat: TextFormat.Plain
                                multiline: true
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: Color.create(aboutSheet.actionColor)
                                }
                            }
                        }
                    }

                    SettingsRow {
                        visible: backend.updateAvailable && backend.updateReleaseUrl.length > 0
                        iconSource: "asset:///icons/ic_info.png"
                        title: backend.i18n.updateOpenRelease
                        showChevron: true
                        compact: true
                        onClicked: backend.openUrl(backend.updateReleaseUrl)
                    }

                    SettingsRow {
                        iconSource: "asset:///icons/ic_info.png"
                        title: backend.i18n.aboutWebsite
                        showChevron: true
                        compact: true
                        onClicked: backend.openUrl("https://mn1356.github.io/MessengerX/")
                    }

                    SettingsRow {
                        iconSource: "asset:///icons/ic_link.png"
                        title: backend.i18n.aboutSourceCode
                        description: "GitHub"
                        showChevron: true
                        compact: true
                        onClicked: backend.openUrl("https://github.com/MN1356/MessengerX")
                    }

                    SettingsRow {
                        iconSource: "asset:///icons/ic_info.png"
                        title: backend.i18n.aboutCreditsTitle
                        badgeText: aboutSheet.creditsExpanded ? "\u2212" : "+"
                        showDivider: !aboutSheet.creditsExpanded
                        compact: true
                        onClicked: aboutSheet.creditsExpanded = !aboutSheet.creditsExpanded
                    }

                    Container {
                        visible: aboutSheet.creditsExpanded
                        horizontalAlignment: HorizontalAlignment.Fill
                        AboutDetailRow {
                            title: aboutSheet.metaCredit[0]
                            detail: aboutSheet.metaCredit[1]
                        }
                        AboutDetailRow {
                            title: aboutSheet.qnxCredit[0]
                            detail: aboutSheet.qnxCredit[1]
                        }
                        AboutDetailRow {
                            title: aboutSheet.communityCredit[0]
                            detail: aboutSheet.communityCredit[1]
                        }
                    }

                    SettingsRow {
                        iconSource: "asset:///icons/ic_copy.png"
                        title: backend.i18n.aboutLibrariesTitle
                        description: "GNU AGPLv3"
                        badgeText: aboutSheet.librariesExpanded ? "\u2212" : "+"
                        showDivider: !aboutSheet.librariesExpanded
                        compact: true
                        onClicked: aboutSheet.librariesExpanded = !aboutSheet.librariesExpanded
                    }

                    Container {
                        visible: aboutSheet.librariesExpanded
                        horizontalAlignment: HorizontalAlignment.Fill

                        AboutDetailRow {
                            title: "mautrix-meta"
                            detail: "tulir · " + backend.i18n.aboutLibraryMeta
                            license: "AGPLv3"
                        }
                        AboutDetailRow {
                            title: "whatsmeow"
                            detail: "tulir · " + backend.i18n.aboutLibraryWhatsmeow
                            license: "MPL-2.0"
                        }
                        AboutDetailRow {
                            title: "Pion WebRTC"
                            detail: backend.i18n.aboutLibraryWebRTC
                            license: "MIT"
                        }
                        AboutDetailRow {
                            title: "libopus & SpeexDSP"
                            detail: backend.i18n.aboutLibraryAudio
                            license: "BSD-3-Clause"
                        }
                        AboutDetailRow {
                            title: "FFmpeg / libq10video"
                            detail: backend.i18n.aboutLibraryVideo
                            license: "LGPL-2.1"
                        }
                        AboutDetailRow {
                            title: "XIAZY/go-qnx"
                            detail: backend.i18n.aboutLibraryGoQnx
                            license: "BSD-3-Clause"
                        }
                        AboutDetailRow {
                            title: "BBerryLife/zalo10 & Cascades SDK"
                            detail: backend.i18n.aboutLibraryCascades
                            license: "BB10 NDK"
                        }
                    }

                    Label {
                        text: backend.i18n.aboutDisclaimer
                        textFormat: TextFormat.Plain
                        multiline: true
                        horizontalAlignment: HorizontalAlignment.Fill
                        topMargin: ui.du(1.7)
                        bottomMargin: 0
                        leftMargin: ui.du(2.7)
                        rightMargin: ui.du(2.7)
                        textStyle {
                            fontSize: FontSize.XSmall
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }
            }
        }
    }
}
