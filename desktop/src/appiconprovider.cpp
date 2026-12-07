#include "appiconprovider.h"

#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QIcon>
#include <QStandardPaths>
#include <QTextStream>
#include <QUrl>

AppIconProvider::AppIconProvider()
    : QQuickImageProvider(QQuickImageProvider::Pixmap) {}

void AppIconProvider::indexDesktopFiles() {
    if (m_indexed)
        return;
    m_indexed = true;

    const QStringList dirs = QStandardPaths::standardLocations(QStandardPaths::ApplicationsLocation);
    for (const QString &dirPath : dirs) {
        QDir dir(dirPath);
        if (!dir.exists())
            continue;
        for (const QFileInfo &fi : dir.entryInfoList({"*.desktop"}, QDir::Files)) {
            QFile f(fi.filePath());
            if (!f.open(QIODevice::ReadOnly | QIODevice::Text))
                continue;
            QString iconName;
            QString wmClass;
            bool inDesktopEntry = false;
            QTextStream in(&f);
            while (!in.atEnd()) {
                const QString line = in.readLine().trimmed();
                if (line.startsWith('[')) {
                    inDesktopEntry = (line == "[Desktop Entry]");
                    continue;
                }
                if (!inDesktopEntry)
                    continue;
                if (line.startsWith("Icon="))
                    iconName = line.mid(5).trimmed();
                else if (line.startsWith("StartupWMClass="))
                    wmClass = line.mid(15).trimmed();
            }
            if (iconName.isEmpty())
                continue;
            const QString base = fi.completeBaseName().toLower();
            if (!m_desktopIcons.contains(base))
                m_desktopIcons.insert(base, iconName);
            if (!wmClass.isEmpty()) {
                const QString key = wmClass.toLower();
                if (!m_desktopIcons.contains(key))
                    m_desktopIcons.insert(key, iconName);
            }
        }
    }
}

QString AppIconProvider::resolveIconName(const QString &appClass) {
    const QString clean = QUrl::fromPercentEncoding(appClass.toUtf8()).trimmed();
    if (clean.isEmpty())
        return {};

    const QString lower = clean.toLower();
    if (QIcon::hasThemeIcon(clean))
        return clean;
    if (QIcon::hasThemeIcon(lower))
        return lower;

    indexDesktopFiles();
    if (const QString mapped = m_desktopIcons.value(lower); !mapped.isEmpty())
        return mapped;

    // Try last dot segment (e.g. org.kde.krita -> krita) or first hyphen token.
    if (const int dot = lower.lastIndexOf('.'); dot >= 0 && dot + 1 < lower.size()) {
        const QString tail = lower.mid(dot + 1);
        if (QIcon::hasThemeIcon(tail))
            return tail;
        if (const QString mapped = m_desktopIcons.value(tail); !mapped.isEmpty())
            return mapped;
    }
    if (const int dash = lower.indexOf('-'); dash > 0) {
        const QString head = lower.left(dash);
        if (QIcon::hasThemeIcon(head))
            return head;
        if (const QString mapped = m_desktopIcons.value(head); !mapped.isEmpty())
            return mapped;
    }
    return {};
}

QPixmap AppIconProvider::requestPixmap(const QString &id, QSize *size, const QSize &requestedSize) {
    const int dim = requestedSize.width() > 0 ? requestedSize.width() : 28;
    const QString iconName = resolveIconName(id);

    QIcon icon;
    if (!iconName.isEmpty()) {
        if (QFileInfo::exists(iconName))
            icon = QIcon(iconName);
        else
            icon = QIcon::fromTheme(iconName);
    }

    QPixmap pm;
    if (!icon.isNull())
        pm = icon.pixmap(dim, dim);

    if (pm.isNull()) {
        pm = QPixmap(1, 1);
        pm.fill(Qt::transparent);
    }
    if (size)
        *size = pm.size();
    return pm;
}
