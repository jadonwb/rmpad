#include <QDir>
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocalServer>
#include <QLocalSocket>
#include <QQmlApplicationEngine>
#include <QQmlContext>
#include <QQuickItem>
#include <QQuickStyle>
#include <QQuickWindow>
#include <QRegularExpression>
#include <QTemporaryDir>
#include <QtTest>

#include "appiconprovider.h"
#include "backend.h"
#include "theme.h"
#include "translator.h"

namespace {

bool write(const QString &path, const QByteArray &contents) {
    QFile file(path);
    return file.open(QIODevice::WriteOnly) && file.write(contents) == contents.size();
}

int lines(const QString &path) {
    QFile file(path);
    return file.open(QIODevice::ReadOnly) ? file.readAll().count('\n') : 0;
}

// The window's item with this objectName. What a Repeater, ListView or Loader
// makes isn't a QObject child of the window, so findChild never finds it; walk
// the items instead. Popups aren't items: find those with findChild.
QQuickItem *item(QQuickItem *from, const QString &name) {
    for (auto *child : from->childItems()) {
        if (child->objectName() == name)
            return child;
        if (auto *found = item(child, name))
            return found;
    }
    return nullptr;
}

QString fakeCli(const QString &directory) {
    const QString command = directory + "/fake-rmpad";
    const QByteArray script =
        "#!/bin/bash\n"
        "echo \"$@\" >> '" + directory.toUtf8() + "/cli.log'\n"
        "case \"$1\" in\n"
        "  status)\n"
        "    if [ -f '" + directory.toUtf8() + "/state.json' ]; then\n"
        "      cat '" + directory.toUtf8() + "/state.json'\n"
        "      exit 0\n"
        "    fi\n"
        "    echo '{\"running\":false}'\n"
        "    exit 3\n"
        "    ;;\n"
        "  list-windows)\n"
        "    echo '[{\"address\":\"0x111\",\"class\":\"sketch\",\"title\":\"Sketch\",\"label\":\"Sketch (sketch)\",\"workspace\":1,\"w\":1200,\"h\":800},{\"address\":\"0x222\",\"class\":\"rmpad-gui\",\"title\":\"reMarkable Pad\",\"label\":\"reMarkable Pad\",\"workspace\":1,\"w\":700,\"h\":500}]'\n"
        "    exit 0\n"
        "    ;;\n"
        "  start)\n"
        "    echo '{\"running\":true,\"connected\":true,\"waiting\":false,\"tablet_name\":\"Paper Pro\",\"target_kind\":\"desktop\",\"target_label\":\"Whole Desktop\",\"mapped_rect\":\"2560x1440 @ 0,0\",\"visible\":true}'\n"
        "    exit 0\n"
        "    ;;\n"
        "  stop)\n"
        "    exit 0\n"
        "    ;;\n"
        "  test)\n"
        "    echo 'SSH reachable: root@10.11.99.1'\n"
        "    exit 0\n"
        "    ;;\n"
        "  pick)\n"
        "    echo '{\"kind\":\"region\",\"value\":\"10,20,800,600\",\"label\":\"Region 800x600 @ 10,20\"}'\n"
        "    exit 0\n"
        "    ;;\n"
        "esac\n";
    write(command, script);
    QFile::setPermissions(command, QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner);
    return command;
}

// A hyprctl that answers with response.json beside it and counts its calls.
QString fakeHyprctl(const QString &directory) {
    const QString command = directory + "/hyprctl";
    write(command, "#!/bin/bash\necho >> '" + directory.toUtf8() + "/calls'\ncat '" + directory.toUtf8()
                       + "/response.json'\n");
    QFile::setPermissions(command, QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner);
    return command;
}

QJsonObject readCatalog(const QString &path) {
    QFile file(path);
    return file.open(QIODevice::ReadOnly) ? QJsonDocument::fromJson(file.readAll()).object() : QJsonObject();
}

// The placeholders in a text, sorted: %1 to %99, and the count (%n, %Ln).
QStringList placeholders(const QString &text) {
    static const QRegularExpression placeholder("%L?(?:[1-9][0-9]?|n)");
    QStringList found;
    for (auto it = placeholder.globalMatch(text); it.hasNext();)
        found << it.next().captured();
    found.sort();
    return found;
}

// Every text the sources hand to qsTr() or tr(), and whether a call passes it
// a count. It walks the code a token at a time, so a string never hides a
// comment or the other way round, C++'s adjacent literals join, and QML's
// single quotes count. A text that isn't a literal can't be in a catalog.
QMap<QString, bool> translatables(const QString &folder, QStringList *problems) {
    QMap<QString, bool> found;
    for (const QFileInfo &info : QDir(folder).entryInfoList({"*.qml", "*.js", "*.cpp", "*.h"}, QDir::Files)) {
        QFile file(info.filePath());
        if (!file.open(QIODevice::ReadOnly))
            continue;
        const QString code = QString::fromUtf8(file.readAll());
        qsizetype i = 0;
        auto literal = [&](QString *text) {
            const QChar quote = code[i++];
            for (; i < code.size() && code[i] != quote; ++i) {
                if (code[i] == '\\' && i + 1 < code.size()) {
                    const QChar escaped = code[++i];
                    const int digits = escaped == 'u' ? 4 : escaped == 'x' ? 2 : 0;
                    bool hex = false;
                    const ushort unit = code.mid(i + 1, digits).toUShort(&hex, 16);
                    if (digits && hex) {
                        *text += QChar(unit);
                        i += digits;
                    } else {
                        *text += escaped == 'n' ? QChar('\n') : escaped == 't' ? QChar('\t') : escaped;
                    }
                } else {
                    *text += code[i];
                }
            }
            ++i;
        };
        auto skipSpace = [&] {
            while (i < code.size() && code[i].isSpace())
                ++i;
        };
        while (i < code.size()) {
            const QChar c = code[i];
            if (code.mid(i, 2) == "//") {
                i = code.indexOf('\n', i);
                if (i < 0)
                    break;
            } else if (code.mid(i, 2) == "/*") {
                i = code.indexOf("*/", i + 2);
                if (i < 0)
                    break;
                i += 2;
            } else if (c == '"' || c == '\'') {
                QString skipped;
                literal(&skipped);
            } else if (c.isLetter() || c == '_') {
                const qsizetype start = i;
                while (i < code.size() && (code[i].isLetterOrNumber() || code[i] == '_'))
                    ++i;
                const QString word = code.mid(start, i - start);
                skipSpace();
                if ((word != "qsTr" && word != "tr") || i >= code.size() || code[i] != '(')
                    continue;
                ++i;
                skipSpace();
                if (i >= code.size() || (code[i] != '"' && code[i] != '\'')) {
                    *problems << info.fileName() + ": not a literal: " + code.mid(start, 40);
                    continue;
                }
                QString text;
                do {
                    literal(&text);
                    skipSpace();
                } while (i < code.size() && code[i] == '"');
                // The arguments after the text, to the call's closing parenthesis.
                int depth = 0, commas = 0;
                while (i < code.size()) {
                    const QChar d = code[i];
                    if (d == '"' || d == '\'') {
                        QString skipped;
                        literal(&skipped);
                        continue;
                    }
                    if (d == '(' || d == '[' || d == '{')
                        ++depth;
                    else if ((d == ')' || d == ']' || d == '}') && depth-- == 0)
                        break;
                    else if (d == ',' && depth == 0)
                        ++commas;
                    ++i;
                }
                found[text] = found.value(text) || commas >= 2;
            } else {
                ++i;
            }
        }
    }
    return found;
}

} // namespace

class RemarkablePadTests : public QObject {
    Q_OBJECT

private slots:
    void initTestCase() { QQuickStyle::setStyle("Material"); }

    void backendSavesAndLoadsConfig() {
        QTemporaryDir dir;
        const QString cfgPath = dir.filePath("config.json");
        const QString statePath = dir.filePath("state.json");
        const QString cli = fakeCli(dir.path());

        Backend backend(cfgPath, statePath, cli);
        QVERIFY(!backend.hasConfiguredTablet());

        // Validation rejects empty host in SSH mode.
        QVERIFY(!backend.saveTablet("", "Paper Pro", "ssh", "", "", 2002, true, true));
        QVERIFY(backend.feedbackIsError());

        // Save first tablet -> becomes default & selected, stretch defaults true.
        QVERIFY(backend.saveTablet("", "Paper Pro", "ssh", "root@10.11.99.1", "", 2002, true, true));
        QVERIFY(backend.hasConfiguredTablet());
        QCOMPARE(backend.defaultTablet(), QString("Paper Pro"));
        QCOMPARE(backend.selectedTablet(), QString("Paper Pro"));

        // Second backend instance reads the exact saved JSON.
        Backend reloaded(cfgPath, statePath, cli);
        QVERIFY(reloaded.hasConfiguredTablet());
        QCOMPARE(reloaded.tablets().size(), 1);
        QCOMPARE(reloaded.tablets().first().toMap().value("host").toString(), QString("root@10.11.99.1"));
        QCOMPARE(reloaded.tablets().first().toMap().value("stretch").toBool(), true);

        // Delete removes it cleanly.
        QVERIFY(reloaded.deleteTablet("Paper Pro"));
        QVERIFY(!reloaded.hasConfiguredTablet());
    }

    void backendControlsCliAndWatchesState() {
        QTemporaryDir dir;
        const QString cfgPath = dir.filePath("config.json");
        const QString statePath = dir.filePath("state.json");
        const QString cli = fakeCli(dir.path());

        Backend backend(cfgPath, statePath, cli);
        QVERIFY(backend.saveTablet("", "Paper Pro", "ssh", "root@10.11.99.1", "", 2002, true, true));

        // Windows list filters out rmpad-gui itself.
        QTRY_COMPARE(backend.windows().size(), 1);
        QCOMPARE(backend.windows().first().toMap().value("className").toString(), QString("sketch"));

        // Starting desktop updates running/connected state from CLI output.
        backend.startDesktop();
        QTRY_VERIFY(backend.running());
        QVERIFY(backend.connected());
        QCOMPARE(backend.targetLabel(), QString("Whole Desktop"));

        // Test connection succeeds asynchronously.
        backend.testTabletConnection("ssh", "root@10.11.99.1", "", 2002);
        QTRY_VERIFY(!backend.testing());
        QVERIFY(backend.testSuccess());
        QVERIFY(backend.testMessage().contains("SSH reachable"));

        // Stopping clears running state.
        backend.stopSession();
        QTRY_VERIFY(!backend.running());

        // External write to state.json wakes watcher without polling.
        QVERIFY(write(statePath, R"json({"running":true,"connected":false,"waiting":true,"tablet_name":"Paper Pro","target_kind":"window","target_value":"0x111","target_label":"Sketch (sketch)"})json"));
        QTRY_VERIFY(backend.running());
        QVERIFY(backend.waiting());
        QCOMPARE(backend.targetLabel(), QString("Sketch (sketch)"));
    }

    void themeFallsBack() {
        QTemporaryDir dir;
        Theme theme(dir.path());
        QCOMPARE(theme.accent(), QColor("#FFD60A"));
        QCOMPARE(theme.accentForeground(), QColor("black"));
        QVERIFY(!theme.light());
        QCOMPARE(theme.radius(), 0);
    }

    void themeReadsThePalette() {
        QTemporaryDir dir;
        QVERIFY(QDir(dir.path()).mkpath("theme"));
        QVERIFY(write(dir.path() + "/theme/colors.toml", "mode = \"light\"\n"
                                                         "theme_type = \"dark\"\n"
                                                         "accent = \"#112233\"\n"
                                                         "bg = #fafafa # paper\n"
                                                         "foreground = '#202020'\n"
                                                         "color1 = \"#aa0000\"\n"));

        Theme theme(dir.path());
        QCOMPARE(theme.accent(), QColor("#112233"));
        QCOMPARE(theme.accentForeground(), QColor("white"));
        QCOMPARE(theme.background(), QColor("#fafafa"));
        QCOMPARE(theme.foreground(), QColor("#202020"));
        QCOMPARE(theme.colors().value("red").value<QColor>(), QColor("#aa0000"));
        QVERIFY(theme.light());
    }

    void themeAsksHyprlandAgainOnlyWhenItReloads() {
        // The fake Hyprland lives outside the theme directory, whose changes
        // the Theme also follows.
        QTemporaryDir dir, hypr;
        const QString command = fakeHyprctl(hypr.path());
        QVERIFY(write(hypr.filePath("response.json"), "{\"int\":4}"));
        QLocalServer events;
        QVERIFY(events.listen(hypr.filePath("events.sock")));

        // Once on start, and once more when the event socket connects.
        Theme theme(dir.path(), nullptr, command, events.fullServerName());
        QTRY_VERIFY(events.hasPendingConnections());
        QLocalSocket *hyprland = events.nextPendingConnection();
        QTRY_COMPARE(lines(hypr.filePath("calls")), 2);
        QTRY_COMPARE(theme.radius(), 4);

        QVERIFY(write(hypr.filePath("response.json"), "{\"int\":10}"));
        QTest::qWait(300);
        QCOMPARE(lines(hypr.filePath("calls")), 2);
        // Events arrive in pieces; only a whole configreloaded line counts.
        hyprland->write("activewindow>>kitty,~\nconfigrel");
        hyprland->flush();
        QTest::qWait(100);
        QCOMPARE(lines(hypr.filePath("calls")), 2);
        hyprland->write("oaded>>\n");
        QTRY_COMPARE(theme.radius(), 10);
        QCOMPARE(lines(hypr.filePath("calls")), 3);
    }

    void themeReachesHyprlandOnceItListens() {
        QTemporaryDir dir, hypr;
        const QString command = fakeHyprctl(hypr.path());
        QVERIFY(write(hypr.filePath("response.json"), "{\"int\":4}"));
        Theme theme(dir.path(), nullptr, command, hypr.filePath("events.sock"));
        QTRY_COMPARE(theme.radius(), 4);

        QVERIFY(write(hypr.filePath("response.json"), "{\"int\":8}"));
        QLocalServer events;
        QVERIFY(events.listen(hypr.filePath("events.sock")));
        QTRY_VERIFY_WITH_TIMEOUT(events.hasPendingConnections(), 5000);
        QTRY_COMPARE(theme.radius(), 8);
    }

    void translatorFallsBackToEnglish() {
        QTemporaryDir dir;
        Translator translator(dir.path() + "/language", dir.path());
        QCOMPARE(translator.language(), QString("en"));
        QVERIFY(translator.translate("Main", "Save").isNull());
    }

    void translatorFollowsTheLanguageFile() {
        QTemporaryDir dir;
        QVERIFY(write(dir.path() + "/language", "pt-BR\n"));
        QVERIFY(write(dir.path() + "/pt.json", R"({"Save": "Guardar", "Open": "Abrir"})"));
        QVERIFY(write(dir.path() + "/pt-BR.json", R"({"Save": "Salvar"})"));

        Translator translator(dir.path() + "/language", dir.path());
        QCOMPARE(translator.language(), QString("pt-BR"));
        QCOMPARE(translator.translate("Main", "Save"), QString("Salvar"));
        QCOMPARE(translator.translate("Main", "Open"), QString("Abrir"));
        QVERIFY(translator.translate("Main", "Quit").isNull());
    }

    void translatorSeesAFirstPick() {
        // Before the first pick there is no ~/.config/omarchy to watch.
        QTemporaryDir dir;
        QVERIFY(write(dir.path() + "/da.json", R"({"Save": "Gem"})"));
        Translator translator(dir.path() + "/omarchy/language", dir.path());
        QVERIFY(QDir(dir.path()).mkpath("omarchy"));
        QVERIFY(write(dir.path() + "/omarchy/language", "da\n"));
        QTRY_COMPARE(translator.translate("Main", "Save"), QString("Gem"));
    }

    void translatorPicksPluralForms() {
        QTemporaryDir dir;
        QVERIFY(write(dir.path() + "/language", "ru\n"));
        QVERIFY(write(dir.path() + "/en.json", R"({"%n clips": {"one": "%n clip", "other": "%n clips"},
                                                   "%n files": {"one": "%n file", "other": "%n files"}})"));
        QVERIFY(write(dir.path() + "/ru.json", R"({"%n clips": {"one": "%n клип", "few": "%n клипа", "many": "%n клипов", "other": "%n клипа"}})"));

        Translator translator(dir.path() + "/language", dir.path());
        QCOMPARE(translator.translate("Main", "%n clips", nullptr, 21), QString("%n клип"));
        QCOMPARE(translator.translate("Main", "%n clips", nullptr, 22), QString("%n клипа"));
        QCOMPARE(translator.translate("Main", "%n clips", nullptr, 25), QString("%n клипов"));
        // An untranslated counted string falls back to English, with English rules.
        QCOMPARE(translator.translate("Main", "%n files", nullptr, 21), QString("%n files"));
    }

    void englishCatalogListsEveryString() {
        // en.json is what translators work from: every text the sources
        // translate is in it, as itself or, when counted, as its English
        // plural forms, and nothing else is.
        const QString sources = QFileInfo(QFINDTESTDATA("../src/Main.qml")).absolutePath();
        QStringList problems;
        const QMap<QString, bool> used = translatables(sources, &problems);
        const QJsonObject english = readCatalog(sources + "/i18n/en.json");
        for (auto it = used.begin(); it != used.end(); ++it) {
            const QJsonValue value = english.value(it.key());
            if (value.isUndefined())
                problems << "missing from en.json: " + it.key();
            else if (it.value() && (value.toObject().keys() != QStringList{"one", "other"}
                                    || value.toObject().value("other").toString() != it.key()))
                problems << "counted, so needs its one and other forms: " + it.key();
            else if (!it.value() && value.toString() != it.key())
                problems << "should be itself: " + it.key();
        }
        for (const QString &key : english.keys())
            if (!used.contains(key))
                problems << "in en.json but no source translates it: " + key;
        QVERIFY2(problems.isEmpty(), qPrintable(problems.join('\n')));
    }

    void catalogsMatchTheEnglishOne() {
        // A catalog may lack a string (it shows in English meanwhile), but what
        // it has translates something in en.json, with the same placeholders,
        // and a counted string has every form its language uses.
        const QString folder = QFileInfo(QFINDTESTDATA("../src/i18n/en.json")).absolutePath();
        const QJsonObject english = readCatalog(folder + "/en.json");
        QStringList problems;
        for (const QFileInfo &file : QDir(folder).entryInfoList({"*.json"}, QDir::Files)) {
            const QString code = file.completeBaseName();
            const QJsonObject catalog = readCatalog(file.filePath());
            if (catalog.isEmpty())
                problems << code + ": not a JSON object, or empty";
            // Some languages reach a form only at a million ("many" in French).
            QSet<QString> categories{"other", Translator::pluralCategory(code, 1000000)};
            for (long long n = 0; n <= 1000; ++n)
                categories << Translator::pluralCategory(code, n);
            for (auto it = catalog.begin(); it != catalog.end(); ++it) {
                const QString where = code + ": " + it.key() + ": ";
                const QJsonValue source = english.value(it.key());
                if (source.isUndefined()) {
                    problems << where + "not in en.json";
                } else if (source.isString()) {
                    if (!it.value().isString() || it.value().toString().isEmpty())
                        problems << where + "needs a translation";
                    else if (placeholders(it.value().toString()) != placeholders(it.key()))
                        problems << where + "has other placeholders than the English";
                } else {
                    const QJsonObject forms = it.value().toObject();
                    const QStringList wanted = placeholders(source.toObject().value("other").toString());
                    for (const QString &category : categories)
                        if (forms.value(category).toString().isEmpty())
                            problems << where + "needs its " + category + " form";
                    // A form other than "other" may say its number in words.
                    for (auto form = forms.begin(); form != forms.end(); ++form) {
                        const QStringList has = placeholders(form.value().toString());
                        QStringList needed = wanted;
                        if (form.key() != "other")
                            needed.removeIf([&](const QString &p) { return p.endsWith('n') && !has.contains(p); });
                        if (has != needed)
                            problems << where + form.key() + " has other placeholders than the English";
                    }
                }
            }
        }
        QVERIFY2(problems.isEmpty(), qPrintable(problems.join('\n')));
    }

    void windowOpensSettingsWhenUnconfiguredAndShowsNoticeOnTargetTab() {
        QTemporaryDir dir;
        Translator translator(dir.path() + "/language");
        QCoreApplication::installTranslator(&translator);
        Theme theme(dir.path());
        const QString cli = fakeCli(dir.path());
        Backend backend(dir.filePath("config.json"), dir.filePath("state.json"), cli);

        QQmlApplicationEngine engine;
        engine.addImageProvider("appicon", new AppIconProvider);
        QStringList warnings;
        connect(&engine, &QQmlEngine::warnings, this, [&](const QList<QQmlError> &errors) {
            for (const auto &error : errors)
                warnings << error.toString();
        });
        engine.rootContext()->setContextProperty("translator", &translator);
        engine.rootContext()->setContextProperty("theme", &theme);
        engine.rootContext()->setContextProperty("backend", &backend);
        engine.load(QUrl("qrc:/Main.qml"));
        QVERIFY(!engine.rootObjects().isEmpty());
        auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().first());
        QVERIFY(window);
        QVERIFY(QTest::qWaitForWindowExposed(window));
        window->requestActivate();
        QVERIFY(QTest::qWaitForWindowActive(window));

        // Unconfigured opens straight to Settings (tab 1).
        QCOMPARE(window->property("activeTab").toInt(), 1);
        // Fixed min/max dimensions ensure Hyprland floats and centers the utility window.
        QCOMPARE(window->minimumWidth(), window->maximumWidth());
        QCOMPARE(window->minimumHeight(), window->maximumHeight());

        // Switching to Target tab shows the "configure first" notice.
        window->setProperty("activeTab", 0);
        auto *notice = item(window->contentItem(), "unconfiguredNotice");
        QVERIFY(notice);
        QVERIFY(notice->isVisible());

        // Save a tablet -> Target controls become visible.
        QVERIFY(backend.saveTablet("", "Paper Pro", "ssh", "root@10.11.99.1", "", 2002, true, true));
        auto *controls = item(window->contentItem(), "targetControls");
        QVERIFY(controls);
        QTRY_VERIFY(controls->isVisible());

        // Shortcuts overlay opens on ? and closes on Escape.
        auto *help = item(window->contentItem(), "help");
        QVERIFY(help);
        QTest::keyClick(window, '?');
        QTRY_VERIFY(help->isVisible());
        QTest::keyClick(window, Qt::Key_Escape);
        QTRY_VERIFY(!help->isVisible());

        QVERIFY2(warnings.isEmpty(), qPrintable(warnings.join('\n')));
        QCoreApplication::removeTranslator(&translator);
    }

    void windowOpensTargetTabWhenConfigured() {
        QTemporaryDir dir;
        Translator translator(dir.path() + "/language");
        QCoreApplication::installTranslator(&translator);
        Theme theme(dir.path());
        const QString cli = fakeCli(dir.path());
        QVERIFY(write(dir.filePath("config.json"),
                      R"({"default_tablet":"Paper Pro","tablets":[{"name":"Paper Pro","mode":"ssh","host":"root@10.11.99.1","port":2002,"orientation":"auto","stretch":false}]})"));
        QVERIFY(write(dir.filePath("state.json"),
                      R"({"running":true,"connected":true,"waiting":false,"tablet_name":"Paper Pro","target_kind":"desktop","target_label":"Whole Desktop","mapped_rect":"2560x1440 @ 0,0","visible":true})"));

        Backend backend(dir.filePath("config.json"), dir.filePath("state.json"), cli);

        QQmlApplicationEngine engine;
        engine.addImageProvider("appicon", new AppIconProvider);
        QStringList warnings;
        connect(&engine, &QQmlEngine::warnings, this, [&](const QList<QQmlError> &errors) {
            for (const auto &error : errors)
                warnings << error.toString();
        });
        engine.rootContext()->setContextProperty("translator", &translator);
        engine.rootContext()->setContextProperty("theme", &theme);
        engine.rootContext()->setContextProperty("backend", &backend);
        engine.load(QUrl("qrc:/Main.qml"));
        QVERIFY(!engine.rootObjects().isEmpty());
        auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().first());
        QVERIFY(window);
        QVERIFY(QTest::qWaitForWindowExposed(window));

        // Configured opens straight to Target tab (tab 0) with active banner visible.
        QCOMPARE(window->property("activeTab").toInt(), 0);
        auto *banner = item(window->contentItem(), "activeSessionBanner");
        QVERIFY(banner);
        QVERIFY(banner->isVisible());

        // Highlighted pick button caption reads on accent.
        auto *pickBtn = item(window->contentItem(), "pickRegionButton");
        QVERIFY(pickBtn);

        QVERIFY2(warnings.isEmpty(), qPrintable(warnings.join('\n')));
        QCoreApplication::removeTranslator(&translator);
    }
};

QTEST_MAIN(RemarkablePadTests)
#include "rmpad-gui_tests.moc"
