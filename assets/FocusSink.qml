import bb.cascades 1.4

// Invisible 1-pixel focus target to prevent Classic trackpad from highlighting the first header button.
Container {
    preferredWidth: 1
    preferredHeight: 1
    locallyFocused: !backend.isPassport
    navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
    navigation.defaultHighlightEnabled: false
}
