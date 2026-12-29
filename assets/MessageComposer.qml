import bb.cascades 1.4

TextArea {
    inputMode: TextAreaInputMode.Chat
    textFormat: TextFormat.Plain
    minHeight: ui.du(6.2)
    autoSize.maxLineCount: 3
    backgroundVisible: false
    focusHighlightEnabled: false
    textStyle.fontSize: FontSize.PercentageValue
    textStyle.fontSizeValue: backend.messageFontPercent
    textStyle.color: Color.create(backend.primaryText)
    input.submitKey: SubmitKey.Send
    input.submitKeyFocusBehavior: SubmitKeyFocusBehavior.Keep
}
