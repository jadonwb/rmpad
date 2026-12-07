#pragma once

#include <QHash>
#include <QQuickImageProvider>
#include <QString>

class AppIconProvider : public QQuickImageProvider {
public:
    AppIconProvider();
    QPixmap requestPixmap(const QString &id, QSize *size, const QSize &requestedSize) override;

private:
    QString resolveIconName(const QString &appClass);
    void indexDesktopFiles();

    bool m_indexed = false;
    QHash<QString, QString> m_desktopIcons;
};
