import bb.cascades 1.4

Sheet {
    id: aboutSheet

    property real z: (backend.deviceModel.indexOf("Passport") >= 0 ? 1.18 : 1.0)
    property string fgPrimary: backend.lightMode ? "#111111" : "#F0F0F0"
    property string fgSecondary: backend.lightMode ? "#5E5E5E" : "#969696"
    property string fgTertiary: backend.lightMode ? "#828282" : "#7D7D7D"
    property string hairlineColor: backend.lightMode ? "#E6E6E6" : "#242424"
    property string accentInfo: backend.lightMode ? "#087099" : "#00A8DF"

    function creditTitle(s) {
        if (!s) {
            return "";
        }
        var clean = s.replace(/^[\u2022\-\s]+/, "");
        var idx = clean.indexOf(":");
        var idxFull = clean.indexOf("\uFF1A");
        if (idxFull >= 0 && (idx < 0 || idxFull < idx)) {
            idx = idxFull;
        }
        return idx > 0 ? clean.substring(0, idx).replace(/\s+$/, "") : clean;
    }

    function creditBody(s) {
        if (!s) {
            return "";
        }
        var clean = s.replace(/^[\u2022\-\s]+/, "");
        var idx = clean.indexOf(":");
        var idxFull = clean.indexOf("\uFF1A");
        if (idxFull >= 0 && (idx < 0 || idxFull < idx)) {
            idx = idxFull;
        }
        return idx > 0 ? clean.substring(idx + 1).replace(/^\s+/, "") : "";
    }

    onClosed: {
        aboutSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: backend.i18n.aboutTitle
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: {
                    aboutSheet.close();
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)

            ScrollView {
                scrollRole: ScrollRole.Main
                scrollViewProperties.scrollMode: ScrollMode.Vertical
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    bottomPadding: ui.du(3.5 * aboutSheet.z)

                    // ── Editorial App Masthead ───────────────────────────
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.5 * aboutSheet.z)
                        rightPadding: ui.du(2.5 * aboutSheet.z)
                        topPadding: ui.du(2.6 * aboutSheet.z)
                        bottomPadding: ui.du(1.6 * aboutSheet.z)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        ImageView {
                            imageSource: "asset:///icons/logo.png"
                            preferredWidth: ui.du(10.0 * aboutSheet.z)
                            preferredHeight: ui.du(10.0 * aboutSheet.z)
                            scalingMethod: ScalingMethod.AspectFit
                            loadEffect: ImageViewLoadEffect.None
                            verticalAlignment: VerticalAlignment.Center
                        }

                        Container {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            leftPadding: ui.du(2.0 * aboutSheet.z)
                            verticalAlignment: VerticalAlignment.Center

                            Label {
                                text: "MessengerX"
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    base: SystemDefaults.TextStyles.BigText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(aboutSheet.fgPrimary)
                                }
                            }

                            Label {
                                text: "v" + backend.appVersion + "  \u00B7  " + backend.deviceModel
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }

                            Label {
                                text: "GNU AGPLv3"
                                topMargin: ui.du(0.15)
                                bottomMargin: 0
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(aboutSheet.accentInfo)
                                }
                            }
                        }
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.5 * aboutSheet.z)
                        rightPadding: ui.du(2.5 * aboutSheet.z)
                        bottomPadding: ui.du(2.2 * aboutSheet.z)

                        Label {
                            text: backend.i18n.aboutDesc
                            multiline: true
                            topMargin: 0
                            bottomMargin: 0
                            horizontalAlignment: HorizontalAlignment.Fill
                            textStyle {
                                base: SystemDefaults.TextStyles.BodyText
                                color: Color.create(aboutSheet.fgSecondary)
                            }
                        }

                        Label {
                            visible: backend.updateStatusText.length > 0
                            text: backend.updateStatusText
                            multiline: true
                            topMargin: ui.du(0.9 * aboutSheet.z)
                            bottomMargin: 0
                            horizontalAlignment: HorizontalAlignment.Fill
                            textStyle {
                                base: SystemDefaults.TextStyles.SmallText
                                color: Color.create(aboutSheet.accentInfo)
                            }
                        }
                    }

                    // ── Section 1: Credits & Contributors ────────────────
                    Header {
                        title: backend.i18n.aboutCreditsTitle
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.5 * aboutSheet.z)
                        rightPadding: ui.du(2.5 * aboutSheet.z)
                        bottomPadding: ui.du(1.0 * aboutSheet.z)

                        // Credit 1: Meta / mautrix / whatsmeow
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.5 * aboutSheet.z)
                            bottomPadding: ui.du(1.5 * aboutSheet.z)

                            Label {
                                text: aboutSheet.creditTitle(backend.i18n.aboutCreditMeta)
                                multiline: true
                                topMargin: 0
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.BodyText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(aboutSheet.fgPrimary)
                                }
                            }

                            Label {
                                text: aboutSheet.creditBody(backend.i18n.aboutCreditMeta)
                                multiline: true
                                topMargin: ui.du(0.3)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // Credit 2: XIAZY (go-qnx)
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.5 * aboutSheet.z)
                            bottomPadding: ui.du(1.5 * aboutSheet.z)

                            Label {
                                text: aboutSheet.creditTitle(backend.i18n.aboutCreditGoQnx)
                                multiline: true
                                topMargin: 0
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.BodyText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(aboutSheet.fgPrimary)
                                }
                            }

                            Label {
                                text: aboutSheet.creditBody(backend.i18n.aboutCreditGoQnx)
                                multiline: true
                                topMargin: ui.du(0.3)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // Credit 3: BB10 Community
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.5 * aboutSheet.z)
                            bottomPadding: ui.du(1.5 * aboutSheet.z)

                            Label {
                                text: aboutSheet.creditTitle(backend.i18n.aboutCreditCommunity)
                                multiline: true
                                topMargin: 0
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.BodyText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(aboutSheet.fgPrimary)
                                }
                            }

                            Label {
                                text: aboutSheet.creditBody(backend.i18n.aboutCreditCommunity)
                                multiline: true
                                topMargin: ui.du(0.3)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }
                    }

                    // ── Section 2: Open-Source Libraries ─────────────────
                    Header {
                        title: backend.i18n.aboutLibrariesTitle
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.5 * aboutSheet.z)
                        rightPadding: ui.du(2.5 * aboutSheet.z)

                        // 1. mautrix-meta
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.4 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "mautrix-meta"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "AGPLv3"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "tulir  \u00B7  Meta Messenger protocol & E2EE Armadillo"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // 2. whatsmeow
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.4 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "whatsmeow"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "MPL-2.0"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "tulir  \u00B7  Signal Protocol (libsignal) cryptographic store"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // 3. Pion WebRTC
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.4 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "Pion WebRTC"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "MIT"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "Peer-to-peer voice & video call engine"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // 4. libopus & SpeexDSP
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.4 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "libopus & SpeexDSP"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "BSD-3-Clause"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "Audio codec & acoustic echo cancellation"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // 5. FFmpeg / libq10video
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.4 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "FFmpeg / libq10video"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "LGPL-2.1"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "H.264 & VP8 video codecs"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // 6. XIAZY/go-qnx
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.4 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "XIAZY/go-qnx"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "BSD-3-Clause"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "Go ARMv7 compiler & runtime for QNX 6.6"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // 7. BBerryLife/zalo10 & BB10 Cascades SDK
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * aboutSheet.z)
                            bottomPadding: ui.du(1.8 * aboutSheet.z)

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Label {
                                    text: "BBerryLife/zalo10 & Cascades SDK"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(aboutSheet.fgPrimary)
                                    }
                                }

                                Label {
                                    text: "BB10 NDK"
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(aboutSheet.fgTertiary)
                                    }
                                }
                            }

                            Label {
                                text: "UI patterns & native BlackBerry 10 Qt 4.8 framework"
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(aboutSheet.fgSecondary)
                                }
                            }
                        }

                        Container {
                            preferredHeight: ui.px(2)
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(aboutSheet.hairlineColor)
                        }

                        // ── Disclaimer Footer ────────────────────────────
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.8 * aboutSheet.z)

                            Label {
                                text: backend.i18n.aboutDisclaimer
                                multiline: true
                                topMargin: 0
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(aboutSheet.fgTertiary)
                                }
                            }
                        }
                    }
                }
            }
        }

        actions: [
            ActionItem {
                title: "Website"
                imageSource: "asset:///icons/ic_info.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                onTriggered: {
                    backend.openUrl("https://mn1356.github.io/MessengerX/");
                }
            },
            ActionItem {
                title: "GitHub"
                imageSource: "asset:///icons/ic_link.png"
                ActionBar.placement: ActionBarPlacement.Signature
                onTriggered: {
                    backend.openUrl("https://github.com/MN1356/MessengerX");
                }
            },
            ActionItem {
                title: backend.i18n.checkUpdates
                imageSource: "asset:///icons/ic_refresh.png"
                enabled: !backend.updateChecking
                ActionBar.placement: ActionBarPlacement.OnBar
                onTriggered: {
                    if (!backend.updateChecking) {
                        backend.checkForUpdates(true);
                    }
                }
            }
        ]
    }
}
