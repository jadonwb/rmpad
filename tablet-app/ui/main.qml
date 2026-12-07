import QtQuick 2.15
import net.asivery.AppLoad 1.0

// Pad Mode — clean blank / dot-grid surface for using the reMarkable as a
// screenless graphics tablet. Stylus input is exclusively grabbed by the
// backend (EVIOCGRAB) so zero strokes leak to xochitl, while finger touch
// continues to operate the top bar buttons and AppLoad exit gesture.
Rectangle {
    id: root
    anchors.fill: parent
    color: "#ffffff"

    property string statusRaw: "waiting"
    property string orientation: "portrait"
    property string listenAddr: "127.0.0.1:2002"
    // 0 = Dots, 1 = Grid, 2 = Blank
    property int gridMode: 0

    signal close

    // Terminate the backend when Pad Mode closes so EVIOCGRAB is released
    // immediately and normal notebook writing resumes.
    function unloading() {
        endpoint.terminate()
    }

    function statusLabel() {
        if (statusRaw.indexOf("connected") === 0)
            return "\u25CF  Connected"
        if (statusRaw.indexOf("error:") === 0)
            return "\u25CF  " + statusRaw.slice(6)
        return "\u25CB  Waiting for desktop (" + listenAddr + ")"
    }

    function orientationLabel() {
        if (orientation === "landscape")
            return "Landscape (USB top)"
        if (orientation === "landscape-ccw")
            return "Landscape (USB bottom)"
        return "Portrait"
    }

    function nextOrientation() {
        if (orientation === "portrait")
            return "landscape"
        if (orientation === "landscape")
            return "landscape-ccw"
        return "portrait"
    }

    function gridLabel() {
        if (gridMode === 0)
            return "Dots"
        if (gridMode === 1)
            return "Grid"
        return "Blank"
    }

    AppLoad {
        id: endpoint
        applicationID: "rmpad"
        onMessageReceived: (type, contents) => {
            if (type === 1) {
                root.statusRaw = contents
            } else if (type === 2) {
                root.orientation = contents
            } else if (type === 3) {
                root.listenAddr = contents
            }
        }
    }

    Component.onCompleted: endpoint.sendMessage(100, "")

    // Crisp e-ink dot or line grid background (painted once per size/mode change)
    Canvas {
        id: gridCanvas
        anchors.top: topBar.bottom
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        visible: root.gridMode !== 2
        onWidthChanged: requestPaint()
        onHeightChanged: requestPaint()
        onVisibleChanged: if (visible) requestPaint()

        Connections {
            target: root
            function onGridModeChanged() { gridCanvas.requestPaint() }
        }

        onPaint: {
            var ctx = getContext("2d")
            ctx.clearRect(0, 0, width, height)
            if (root.gridMode === 0) {
                // High-contrast 6x6px dots tuned for 229 DPI Gallery 3 e-ink
                ctx.fillStyle = "#555555"
                var step = 72
                for (var y = step; y < height; y += step) {
                    for (var x = step; x < width; x += step) {
                        ctx.fillRect(x - 3, y - 3, 6, 6)
                    }
                }
            } else if (root.gridMode === 1) {
                // Subtle 2px grid lines
                ctx.fillStyle = "#888888"
                var gstep = 90
                for (var gy = gstep; gy < height; gy += gstep) {
                    ctx.fillRect(0, gy, width, 2)
                }
                for (var gx = gstep; gx < width; gx += gstep) {
                    ctx.fillRect(gx, 0, 2, height)
                }
            }
        }
    }

    // Minimal finger-tappable button for e-ink
    component PadButton: Rectangle {
        property alias text: btnText.text
        signal clicked
        implicitWidth: btnText.implicitWidth + 40
        height: 62
        radius: 8
        color: "#ffffff"
        border.width: 2
        border.color: "#111111"

        Text {
            id: btnText
            anchors.centerIn: parent
            font.pixelSize: 26
            color: "#111111"
        }

        MouseArea {
            anchors.fill: parent
            onPressed: parent.color = "#e0e0e0"
            onReleased: parent.color = "#ffffff"
            onCanceled: parent.color = "#ffffff"
            onClicked: parent.clicked()
        }
    }

    // Minimal top bar
    Rectangle {
        id: topBar
        anchors.top: parent.top
        anchors.left: parent.left
        anchors.right: parent.right
        height: 92
        color: "#ffffff"

        Row {
            anchors.left: parent.left
            anchors.leftMargin: 24
            anchors.verticalCenter: parent.verticalCenter
            spacing: 16

            Text {
                anchors.verticalCenter: parent.verticalCenter
                text: root.statusLabel()
                font.pixelSize: 28
                font.bold: true
                color: root.statusRaw.indexOf("connected") === 0 ? "#111111" : "#555555"
            }
        }

        Row {
            anchors.right: parent.right
            anchors.rightMargin: 24
            anchors.verticalCenter: parent.verticalCenter
            spacing: 14

            PadButton {
                text: root.orientationLabel()
                onClicked: endpoint.sendMessage(101, root.nextOrientation())
            }

            PadButton {
                text: root.gridLabel()
                onClicked: root.gridMode = (root.gridMode + 1) % 3
            }

            PadButton {
                text: "Exit"
                onClicked: root.close()
            }
        }

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: 2
            color: "#d4d4d4"
        }
    }

    // Subtle footer hint (disappears in Blank mode)
    Text {
        visible: root.gridMode !== 2
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 28
        text: "Stylus active for desktop \u00B7 Use finger for buttons or swipe down from top-center to exit"
        font.pixelSize: 22
        color: "#888888"
    }
}
