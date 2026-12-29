import bb.cascades 1.4

Page {
    id: generalPage
    property variant sheet
    property bool ready: false

    titleBar: TitleBar {
        title: backend.i18n.secGeneral
    }

    onCreationCompleted: {
        ready = true;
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
                topPadding: ui.du(1.8)
                bottomPadding: ui.du(1.4)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)

                DropDown {
                    id: langDropDown
                    title: backend.i18n.language
                    horizontalAlignment: HorizontalAlignment.Fill
                    Option { text: "English"; value: "en"; selected: backend.language == "en" }
                    Option { text: "Ti\u1EBFng Vi\u1EC7t"; value: "vi"; selected: backend.language == "vi" }
                    Option { text: "Espa\u00F1ol"; value: "es"; selected: backend.language == "es" }
                    Option { text: "Fran\u00E7ais"; value: "fr"; selected: backend.language == "fr" }
                    Option { text: "Deutsch"; value: "de"; selected: backend.language == "de" }
                    Option { text: "Portugu\u00EAs"; value: "pt"; selected: backend.language == "pt" }
                    Option { text: "Polski"; value: "pl"; selected: backend.language == "pl" }
                    Option { text: "Bahasa Indonesia"; value: "id"; selected: backend.language == "id" }
                    Option { text: "\u0420\u0443\u0441\u0441\u043A\u0438\u0439"; value: "ru"; selected: backend.language == "ru" }
                    Option { text: "\u7B80\u4F53\u4E2D\u6587"; value: "zh"; selected: backend.language == "zh" }
                    Option { text: "\u65E5\u672C\u8A9E"; value: "ja"; selected: backend.language == "ja" }
                    Option { text: "\uD55C\uAD6D\uC5B4"; value: "ko"; selected: backend.language == "ko" }
                    onSelectedValueChanged: {
                        if (generalPage.ready && selectedValue && selectedValue != backend.language) {
                            backend.setLanguage(selectedValue);
                        }
                    }
                }

                Label {
                    text: backend.i18n.appLanguageDesc
                    multiline: true
                    topMargin: ui.du(0.35)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ImageView {
                    imageSource: "asset:///icons/ic_theme.png"
                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.8)
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.lightMode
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
                        text: backend.i18n.lightModeDesc
                        multiline: true
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.lightMode
                    onCheckedChanged: {
                        if (generalPage.ready && checked != backend.lightMode) {
                            backend.setLightMode(checked);
                        }
                    }
                }
            }

            SettingsSectionDivider {}

            SettingsFontPicker {
                title: backend.i18n.menuFontSize
                description: backend.i18n.menuFontSizeDesc
                sampleText: backend.i18n.menuFontPreview
                selectedLevel: backend.menuFontSizeLevel
                samplePercent: backend.menuFontPercent
                ready: generalPage.ready
                onLevelSelected: { backend.setMenuFontSizeLevel(level); }
            }

            SettingsSectionDivider {}

            SettingsFontPicker {
                title: backend.i18n.fontSize
                description: backend.i18n.messageFontSizeDesc
                sampleText: backend.i18n.fontPreview
                sampleStyle: generalPage.sheet ? generalPage.sheet.emojiStyle : SystemDefaults.TextStyles.BodyText
                selectedLevel: backend.fontSizeLevel
                samplePercent: backend.messageFontPercent
                bubbleSample: true
                ready: generalPage.ready
                onLevelSelected: { backend.setFontSizeLevel(level); }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ImageView {
                    imageSource: "asset:///icons/ic_compact.png"
                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.8)
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.compactMode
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
                        text: backend.i18n.compactModeDesc
                        multiline: true
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.compactMode
                    onCheckedChanged: {
                        if (generalPage.ready && checked != backend.compactMode) {
                            backend.setCompactMode(checked);
                        }
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                ImageView {
                    imageSource: "asset:///icons/ic_call_chat.png"
                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.8)
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.2)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.bbmStyle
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
                        text: backend.i18n.bbmStyleDesc
                        multiline: true
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ActivityIndicator {
                    visible: backend.bbmSwitching
                    running: backend.bbmSwitching
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.0)
                    verticalAlignment: VerticalAlignment.Center
                }

                ToggleButton {
                    id: bbmModeToggle
                    property bool bbmSync: backend.bbmStyle
                    verticalAlignment: VerticalAlignment.Center
                    enabled: !backend.bbmSwitching
                    checked: backend.bbmStyle
                    onBbmSyncChanged: {
                        if (bbmModeToggle.checked != bbmSync) {
                            bbmModeToggle.checked = bbmSync;
                        }
                    }
                    onCheckedChanged: {
                        if (generalPage.ready && !backend.bbmSwitching && checked != backend.bbmStyle) {
                            var target = checked;
                            bbmModeToggle.checked = backend.bbmStyle;
                            backend.requestBbmStyleSwitch(target);
                        }
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ImageView {
                    imageSource: "asset:///icons/ic_account.png"
                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.8)
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.showNicknames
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
                        text: backend.i18n.showNicknamesDesc
                        multiline: true
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.showNicknames
                    onCheckedChanged: {
                        if (generalPage.ready && checked != backend.showNicknames) {
                            backend.setShowNicknames(checked);
                        }
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ImageView {
                    imageSource: "asset:///icons/ic_image.png"
                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.8)
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.compressPhotos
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
                        text: backend.i18n.compressPhotosDesc
                        multiline: true
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.compressImages
                    onCheckedChanged: {
                        if (generalPage.ready && checked != backend.compressImages) {
                            backend.setCompressImages(checked);
                        }
                    }
                }
            }

            SettingsSectionDivider {}

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ImageView {
                    imageSource: "asset:///icons/ic_call.png"
                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: ui.du(5.2)
                    preferredHeight: ui.du(5.2)
                    rightMargin: ui.du(1.8)
                    verticalAlignment: VerticalAlignment.Center
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.vibrateOnRing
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
                        text: backend.i18n.vibrateOnRingDesc
                        multiline: true
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.vibrateOnRing
                    onCheckedChanged: {
                        if (generalPage.ready && checked != backend.vibrateOnRing) {
                            backend.setVibrateOnRing(checked);
                        }
                    }
                }
            }
        }
    }
}
