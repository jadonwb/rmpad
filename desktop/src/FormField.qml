import QtQuick
import QtQuick.Controls
import QtQuick.Layouts

// Flat hairline single-line input matching Omarchy's native app styling.
ColumnLayout {
    id: field

    property string label: ""
    property string placeholderText: ""
    property alias text: textInput.text
    property alias inputMethodHints: textInput.inputMethodHints
    property alias input: textInput
    signal accepted()

    function focusInput() {
        textInput.forceActiveFocus()
        textInput.cursorPosition = textInput.text.length
    }

    Layout.fillWidth: true
    spacing: 5

    Label {
        visible: field.label !== ""
        Layout.fillWidth: true
        text: field.label
        color: Qt.alpha(theme.foreground, 0.72)
        font.pixelSize: 12
        font.weight: Font.Medium
        elide: Text.ElideRight
    }

    Rectangle {
        Layout.fillWidth: true
        Layout.preferredHeight: 36
        radius: Math.min(6, theme.radius > 0 ? theme.radius : 4)
        color: Qt.alpha(theme.foreground, theme.light ? 0.04 : 0.06)
        border.width: 1
        border.color: textInput.activeFocus ? theme.accent : Qt.alpha(theme.foreground, theme.light ? 0.16 : 0.14)

        TextInput {
            id: textInput
            anchors.fill: parent
            anchors.leftMargin: 10
            anchors.rightMargin: 10
            verticalAlignment: TextInput.AlignVCenter
            color: theme.foreground
            selectionColor: theme.accent
            selectedTextColor: theme.accentForeground
            font.pixelSize: 13
            selectByMouse: true
            clip: true
            onAccepted: field.accepted()

            Label {
                anchors.verticalCenter: parent.verticalCenter
                anchors.left: parent.left
                anchors.right: parent.right
                visible: textInput.text === "" && field.placeholderText !== ""
                text: field.placeholderText
                color: Qt.alpha(theme.foreground, 0.38)
                font.pixelSize: 13
                elide: Text.ElideRight
            }
        }
    }
}
