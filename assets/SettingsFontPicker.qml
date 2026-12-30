import bb.cascades 1.4

Container {
    id: picker
    property string title: ""
    property string description: ""
    property string sampleText: ""
    property int selectedLevel: 1
    property int samplePercent: 100
    property variant sampleStyle: SystemDefaults.TextStyles.BodyText
    property bool bubbleSample: false
    property bool ready: false
    property bool expanded: false
    signal levelSelected(int level)

    function levelLabel(level) {
        var names = [backend.i18n.fontSmall, backend.i18n.fontNormal,
                     backend.i18n.fontMedium, backend.i18n.fontLarge,
                     backend.i18n.fontXLarge];
        return names[level] + " · " + backend.fontPercentForLevel(level) + "%";
    }

    function selectLevel(level, fromKeyboard) {
        if (fromKeyboard) {
            pickerButton.requestFocus();
        }
        expanded = false;
        if (ready && selectedLevel !== level) {
            levelSelected(level);
        }
    }

    horizontalAlignment: HorizontalAlignment.Fill
    leftPadding: ui.du(2.4)
    rightPadding: ui.du(2.4)
    topPadding: ui.du(1.4)
    bottomPadding: ui.du(1.6)

    Label {
        text: picker.title
        textFormat: TextFormat.Plain
        multiline: true
        horizontalAlignment: HorizontalAlignment.Fill
        topMargin: 0
        bottomMargin: ui.du(0.4)
        textStyle {
            fontSize: FontSize.PercentageValue
            fontSizeValue: backend.menuFontPercent
            color: Color.create(backend.primaryText)
        }
    }

    SettingsFontChoice {
        id: pickerButton
        text: picker.levelLabel(picker.selectedLevel)
        scalePercent: picker.samplePercent
        showChevron: true
        expanded: picker.expanded
        enabled: picker.ready
        onActivated: picker.expanded = !picker.expanded
    }

    Container {
        visible: picker.expanded
        horizontalAlignment: HorizontalAlignment.Fill
        topMargin: ui.px(1)

        SettingsFontChoice {
            text: picker.levelLabel(0)
            scalePercent: picker.samplePercent
            indicator: picker.selectedLevel === 0 ? "\u2713" : ""
            onActivated: picker.selectLevel(0, focused)
        }
        SettingsFontChoice {
            text: picker.levelLabel(1)
            scalePercent: picker.samplePercent
            indicator: picker.selectedLevel === 1 ? "\u2713" : ""
            onActivated: picker.selectLevel(1, focused)
        }
        SettingsFontChoice {
            text: picker.levelLabel(2)
            scalePercent: picker.samplePercent
            indicator: picker.selectedLevel === 2 ? "\u2713" : ""
            onActivated: picker.selectLevel(2, focused)
        }
        SettingsFontChoice {
            text: picker.levelLabel(3)
            scalePercent: picker.samplePercent
            indicator: picker.selectedLevel === 3 ? "\u2713" : ""
            onActivated: picker.selectLevel(3, focused)
        }
        SettingsFontChoice {
            text: picker.levelLabel(4)
            scalePercent: picker.samplePercent
            indicator: picker.selectedLevel === 4 ? "\u2713" : ""
            onActivated: picker.selectLevel(4, focused)
        }
    }

    Label {
        text: picker.description
        textFormat: TextFormat.Plain
        multiline: true
        topMargin: ui.du(0.35)
        bottomMargin: 0
        textStyle {
            fontSize: FontSize.PercentageValue
            fontSizeValue: backend.menuFontPercent * 0.75
            color: Color.create(backend.secondaryText)
        }
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        topMargin: ui.du(0.8)
        leftPadding: picker.bubbleSample ? ui.du(1.35) : 0
        rightPadding: picker.bubbleSample ? ui.du(1.35) : 0
        topPadding: picker.bubbleSample ? ui.du(0.85) : 0
        bottomPadding: picker.bubbleSample ? ui.du(0.85) : 0
        background: picker.bubbleSample ? Color.create(backend.incomingBubbleBg) : Color.Transparent

        Label {
            horizontalAlignment: HorizontalAlignment.Fill
            text: picker.sampleText
            textFormat: TextFormat.Plain
            multiline: true
            topMargin: 0
            bottomMargin: 0
            textStyle {
                base: picker.sampleStyle
                fontSize: FontSize.PercentageValue
                fontSizeValue: picker.samplePercent
                color: Color.create(picker.bubbleSample ? backend.incomingText : backend.primaryText)
            }
        }
    }
}
