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
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.6)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                DropDown {
                    id: fontDropDown
                    title: backend.i18n.fontSize
                    horizontalAlignment: HorizontalAlignment.Fill
                    Option { text: backend.i18n.fontSmall; value: 0; selected: backend.fontSizeLevel == 0 }
                    Option { text: backend.i18n.fontNormal; value: 1; selected: backend.fontSizeLevel == 1 }
                    Option { text: backend.i18n.fontMedium; value: 2; selected: backend.fontSizeLevel == 2 }
                    Option { text: backend.i18n.fontLarge; value: 3; selected: backend.fontSizeLevel == 3 }
                    Option { text: backend.i18n.fontXLarge; value: 4; selected: backend.fontSizeLevel == 4 }
                    onSelectedValueChanged: {
                        if (generalPage.ready && selectedValue !== undefined && selectedValue !== backend.fontSizeLevel) {
                            backend.setFontSizeLevel(selectedValue);
                        }
                    }
                }

                Label {
                    topMargin: ui.du(0.8)
                    text: backend.i18n.fontPreview
                    textFormat: TextFormat.Plain
                    multiline: true
                    textStyle {
                        fontSize: backend.fontSizeLevel == 0 ? FontSize.Small : (backend.fontSizeLevel == 2 ? FontSize.Large : (backend.fontSizeLevel == 3 ? FontSize.XLarge : (backend.fontSizeLevel == 4 ? FontSize.XXLarge : FontSize.Medium)))
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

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
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Medium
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
                            fontSize: FontSize.XSmall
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

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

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
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Medium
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
                            fontSize: FontSize.XSmall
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

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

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
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Medium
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
                            fontSize: FontSize.XSmall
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

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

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
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Medium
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
                            fontSize: FontSize.XSmall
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

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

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
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Medium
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
                            fontSize: FontSize.XSmall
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

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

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
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.Medium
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
                        fontSize: FontSize.XSmall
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
                        hintText: "GIPHY API key"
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
}
