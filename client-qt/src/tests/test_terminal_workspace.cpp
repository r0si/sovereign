#include <QtTest/QtTest>

#include <QApplication>
#include <QCoreApplication>
#include <QElapsedTimer>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLineEdit>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QSettings>
#include <QStandardPaths>
#include <QTabWidget>
#include <QTemporaryDir>
#include <QToolButton>
#include <QUrl>
#include <memory>

#include "core/app_state.h"
#include "core/models.h"
#include "net/transport_iface.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"
#include "ui/views/beacon_inspector_drawer.h"
#include "ui/views/sessions_view.h"
#include "ui/workspaces/terminal_workspace.h"

namespace {

struct RecordedPost {
    QString path;
    QJsonValue body;
};

class RecordingTransport : public sovereign::net::TransportIface {
    Q_OBJECT
public:
    explicit RecordingTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }

    void login(const QString&, const QString&, sovereign::net::ApiCallback) override {}
    void get(const QString&, sovereign::net::ApiCallback cb) override {
        if (cb) {
            cb(QByteArrayLiteral("[]"), 200, {});
        }
    }
    void postJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        posts.append({path, body});
        if (cb) {
            cb(QByteArrayLiteral("{\"task_id\":\"t-1\"}"), nextPostStatus, nextPostError);
        }
    }
    void putJson(const QString&, const QJsonValue&, sovereign::net::ApiCallback) override {}
    void deleteReq(const QString&, sovereign::net::ApiCallback) override {}
    void postRaw(const QString&, const QByteArray&, const QString&, sovereign::net::ApiCallback) override {}

    int nextPostStatus = 200;
    QString nextPostError;
    QList<RecordedPost> posts;

private:
    QUrl m_baseUrl;
};

sovereign::core::Beacon makeBeacon(const QString& id,
                                   const QString& hostname = QStringLiteral("WIN-DC01"),
                                   const QString& username = QStringLiteral("CORP\\ops"),
                                   const QString& ip = QStringLiteral("10.10.0.10")) {
    sovereign::core::Beacon b;
    b.id = id;
    b.hostname = hostname;
    b.internalIp = ip;
    b.username = username;
    b.os = QStringLiteral("windows");
    b.arch = QStringLiteral("amd64");
    b.integrity = QStringLiteral("high");
    b.status = QStringLiteral("online");
    return b;
}

} // namespace

class TerminalWorkspaceTest : public QObject {
    Q_OBJECT

private:
    std::unique_ptr<QTemporaryDir> m_settingsDir;

private slots:
    void initTestCase() {
        QStandardPaths::setTestModeEnabled(true);
        m_settingsDir = std::make_unique<QTemporaryDir>(
            QCoreApplication::applicationDirPath() + QStringLiteral("/terminal-ws-settings-XXXXXX"));
        QVERIFY2(m_settingsDir->isValid(), qPrintable(m_settingsDir->errorString()));
        QSettings::setDefaultFormat(QSettings::IniFormat);
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, m_settingsDir->path());
        if (auto* app = qobject_cast<QApplication*>(QCoreApplication::instance())) {
            sovereign::theme::applyLightTheme(*app);
        }
    }

    void cleanupTestCase() {
        m_settingsDir.reset();
    }

    void burstOutputIsCoalescedAndBounded() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-burst"));

        sovereign::ui::TerminalWorkspace term(beacon, &state, &transport);

        QElapsedTimer timer;
        timer.start();
        for (int i = 0; i < 25000; ++i) {
            term.appendOutput(QStringLiteral("burst-line-%1").arg(i), QStringLiteral("stdout"));
        }
        // Output should be queued for coalescing rather than synchronously formatted 25k times.
        QCOMPARE(term.blockCount(), 1);

        term.flushOutputNow();
        const qint64 elapsedMs = timer.elapsed();

        QVERIFY2(term.blockCount() <= 20000,
                 qPrintable(QStringLiteral("Expected blockCount <= 20000, got %1").arg(term.blockCount())));
        QVERIFY2(term.blockCount() >= 19000,
                 qPrintable(QStringLiteral("Expected bounded ring buffer near 20000, got %1").arg(term.blockCount())));
        QVERIFY2(elapsedMs < 2000,
                 qPrintable(QStringLiteral("Burst flush took too long: %1 ms").arg(elapsedMs)));

        auto* edit = term.findChild<QPlainTextEdit*>(QStringLiteral("terminalOutputView"));
        QVERIFY(edit != nullptr);
        QVERIFY(edit->toPlainText().contains(QStringLiteral("burst-line-24999")));
        QVERIFY(!edit->toPlainText().contains(QStringLiteral("burst-line-0\n")));

        // Verify 50ms coalescing timer auto-flushes without manual flushOutputNow().
        term.appendOutput(QStringLiteral("auto-flushed-line"), QStringLiteral("success"));
        QTRY_VERIFY_WITH_TIMEOUT(edit->toPlainText().contains(QStringLiteral("auto-flushed-line")), 500);
    }

    void historyNavigationAndThemeToggle() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-hist"));

        sovereign::ui::TerminalWorkspace term(beacon, &state, &transport);

        QCOMPARE(term.terminalTheme(), sovereign::ui::TerminalTheme::PaperLight);
        QCOMPARE(term.terminalBackgroundColor(), QColor(QStringLiteral("#FAFAFA")));

        term.submitCommand(QStringLiteral("whoami"));
        term.submitCommand(QStringLiteral("ls"));
        term.submitCommand(QStringLiteral("ls")); // adjacent duplicate must be deduplicated

        QCOMPARE(term.commandHistory(), QStringList({QStringLiteral("whoami"), QStringLiteral("ls")}));
        QCOMPARE(transport.posts.size(), 3);
        QCOMPARE(transport.posts.at(0).path, QStringLiteral("/agents/b-hist/command"));
        QCOMPARE(transport.posts.at(0).body.toObject().value(QStringLiteral("command")).toString(),
                 QStringLiteral("whoami"));
        QCOMPARE(transport.posts.at(1).body.toObject().value(QStringLiteral("command")).toString(),
                 QStringLiteral("ls"));

        QVERIFY(term.currentInputText().isEmpty());
        term.navigateHistoryUp();
        QCOMPARE(term.currentInputText(), QStringLiteral("ls"));
        term.navigateHistoryUp();
        QCOMPARE(term.currentInputText(), QStringLiteral("whoami"));
        term.navigateHistoryDown();
        QCOMPARE(term.currentInputText(), QStringLiteral("ls"));
        term.navigateHistoryDown();
        QVERIFY(term.currentInputText().isEmpty());

        auto* themeBtn = term.findChild<QToolButton*>(QStringLiteral("terminalThemeToggleBtn"));
        QVERIFY(themeBtn != nullptr);
        themeBtn->click();

        QCOMPARE(term.terminalTheme(), sovereign::ui::TerminalTheme::DarkSlate);
        QCOMPARE(term.terminalBackgroundColor(), QColor(QStringLiteral("#1E2430")));

        themeBtn->click();
        QCOMPARE(term.terminalTheme(), sovereign::ui::TerminalTheme::PaperLight);
        QCOMPARE(term.terminalBackgroundColor(), QColor(QStringLiteral("#FAFAFA")));
    }

    void taskUpdatedForMatchingBeaconStreamsOutput() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-target"));

        sovereign::ui::TerminalWorkspace term(beacon, &state, &transport);

        sovereign::core::Task otherTask;
        otherTask.id = QStringLiteral("t-other");
        otherTask.beaconId = QStringLiteral("b-other");
        otherTask.command = QStringLiteral("hostname");
        otherTask.status = QStringLiteral("completed");
        otherTask.output = QStringLiteral("FOREIGN-BEACON-SECRET");
        emit state.taskUpdated(otherTask);

        sovereign::core::Task matchingTask;
        matchingTask.id = QStringLiteral("t-match");
        matchingTask.beaconId = QStringLiteral("b-target");
        matchingTask.command = QStringLiteral("whoami");
        matchingTask.status = QStringLiteral("running");
        matchingTask.output = QStringLiteral("CORP\\ops");
        emit state.taskUpdated(matchingTask);

        // Incremental update appends only the delta without duplicating earlier chunk.
        matchingTask.status = QStringLiteral("completed");
        matchingTask.output = QStringLiteral("CORP\\ops\nNT AUTHORITY\\INTERACTIVE");
        emit state.taskUpdated(matchingTask);

        term.flushOutputNow();

        auto* edit = term.findChild<QPlainTextEdit*>(QStringLiteral("terminalOutputView"));
        QVERIFY(edit != nullptr);
        const QString text = edit->toPlainText();
        QVERIFY(text.contains(QStringLiteral("CORP\\ops")));
        QVERIFY(text.contains(QStringLiteral("NT AUTHORITY\\INTERACTIVE")));
        QVERIFY(!text.contains(QStringLiteral("CORP\\ops\n\nNT AUTHORITY\\INTERACTIVE")));
        QCOMPARE(text.count(QStringLiteral("CORP\\ops")), 1);
        QVERIFY(!text.contains(QStringLiteral("FOREIGN-BEACON-SECRET")));
    }

    void mainWindowOpensTerminalWorkspaceForBeacon() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-mw-term"), QStringLiteral("APP-09"));
        state.setBeacons({beacon});

        sovereign::ui::MainWindow win(&state, &transport);
        win.sessionsView()->selectBeaconById(QStringLiteral("b-mw-term"));

        auto* termBtn = win.beaconInspector()->findChild<QPushButton*>(QStringLiteral("openTerminalBtn"));
        QVERIFY(termBtn != nullptr);
        termBtn->click();

        QVERIFY(win.hasWorkspaceTab(QStringLiteral("terminal:b-mw-term")));
        auto* tabs = win.findChild<QTabWidget*>(QStringLiteral("workspaceTabs"));
        QVERIFY(tabs != nullptr);
        auto* ws = qobject_cast<sovereign::ui::TerminalWorkspace*>(tabs->currentWidget());
        QVERIFY(ws != nullptr);
        QCOMPARE(ws->beacon().id, QStringLiteral("b-mw-term"));

        // Re-opening focuses existing tab rather than creating a duplicate.
        termBtn->click();
        QCOMPARE(win.workspaceTabCount(), 1);
    }

    void searchClearAndExportLogWork() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-io"));

        sovereign::ui::TerminalWorkspace term(beacon, &state, &transport);
        term.appendOutput(QStringLiteral("alpha line"), QStringLiteral("stdout"));
        term.appendOutput(QStringLiteral("needle match here"), QStringLiteral("success"));
        term.flushOutputNow();

        term.toggleSearchBar();
        auto* searchBar = term.findChild<QWidget*>(QStringLiteral("terminalSearchBar"));
        auto* searchEdit = term.findChild<QLineEdit*>(QStringLiteral("terminalSearchEdit"));
        auto* nextBtn = term.findChild<QToolButton*>(QStringLiteral("terminalSearchNextBtn"));
        QVERIFY(searchBar && searchEdit && nextBtn);
        QVERIFY(!searchBar->isHidden());

        searchEdit->setText(QStringLiteral("needle"));
        nextBtn->click();
        auto* edit = term.findChild<QPlainTextEdit*>(QStringLiteral("terminalOutputView"));
        QVERIFY(edit != nullptr);
        QCOMPARE(edit->textCursor().selectedText(), QStringLiteral("needle"));

        const QString logPath = m_settingsDir->filePath(QStringLiteral("exported.log"));
        QString err;
        QVERIFY2(term.exportLogToFile(logPath, &err), qPrintable(err));
        QFile f(logPath);
        QVERIFY(f.open(QIODevice::ReadOnly | QIODevice::Text));
        const QString saved = QString::fromUtf8(f.readAll());
        QVERIFY(saved.contains(QStringLiteral("alpha line")));
        QVERIFY(saved.contains(QStringLiteral("needle match here")));

        auto* clearBtn = term.findChild<QPushButton*>(QStringLiteral("terminalClearBtn"));
        QVERIFY(clearBtn != nullptr);
        clearBtn->click();
        QVERIFY(edit->toPlainText().isEmpty());
    }

    void tabKeyCompletesBuiltinCommandsAndThemeRetintsMultiColorSpans() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-tab"));

        sovereign::ui::TerminalWorkspace term(beacon, &state, &transport);
        term.appendOutput(QStringLiteral("prompt line"), QStringLiteral("command"));
        term.appendOutput(QStringLiteral("ok line"), QStringLiteral("success"));
        term.appendOutput(QStringLiteral("err line"), QStringLiteral("error"));
        term.appendOutput(QStringLiteral("muted line"), QStringLiteral("muted"));
        term.flushOutputNow();

        // Multi-span theme toggle must re-tint without iterator invalidation.
        term.setTerminalTheme(sovereign::ui::TerminalTheme::DarkSlate);
        QCOMPARE(term.terminalBackgroundColor(), QColor(QStringLiteral("#1E2430")));
        term.setTerminalTheme(sovereign::ui::TerminalTheme::PaperLight);
        QCOMPARE(term.terminalBackgroundColor(), QColor(QStringLiteral("#FAFAFA")));

        auto* input = term.findChild<QLineEdit*>(QStringLiteral("terminalInputEdit"));
        QVERIFY(input != nullptr);

        // Unique prefix completes immediately on Tab.
        input->setText(QStringLiteral("wh"));
        QTest::keyClick(input, Qt::Key_Tab);
        QCOMPARE(input->text(), QStringLiteral("whoami"));

        // Ambiguous prefix opens completer popup on first Tab, accepts on second Tab.
        input->setText(QStringLiteral("p"));
        QTest::keyClick(input, Qt::Key_Tab);
        QTest::keyClick(input, Qt::Key_Tab);
        QVERIFY(input->text() == QStringLiteral("ps") ||
                input->text() == QStringLiteral("pwd") ||
                input->text() == QStringLiteral("persist"));
    }

    void streamedTaskOutputAndShellOutputFramesRenderOver4KB() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-stream"));

        sovereign::ui::TerminalWorkspace term(beacon, &state, &transport);

        // Build > 4 KB shell result split across multiple task_output frames, matching server_ws.go.
        QString chunk1;
        for (int i = 0; i < 120; ++i) {
            chunk1 += QStringLiteral("stream-line-%1-0123456789abcdef\n").arg(i);
        }
        QString chunk2;
        for (int i = 120; i < 240; ++i) {
            chunk2 += QStringLiteral("stream-line-%1-0123456789abcdef\n").arg(i);
        }
        QVERIFY(chunk1.size() + chunk2.size() > 4096);

        // Foreign beacon's task_output must be ignored.
        state.handleWsFrame(QStringLiteral("task_output"), QJsonObject{
            {QStringLiteral("agent_id"), QStringLiteral("b-other")},
            {QStringLiteral("task_id"), 99},
            {QStringLiteral("chunk"), QStringLiteral("FOREIGN-STREAM-DATA\n")},
            {QStringLiteral("done"), true},
            {QStringLiteral("seq"), 0},
        });

        state.handleWsFrame(QStringLiteral("task_output"), QJsonObject{
            {QStringLiteral("agent_id"), QStringLiteral("b-stream")},
            {QStringLiteral("task_id"), 42},
            {QStringLiteral("chunk"), chunk1},
            {QStringLiteral("done"), false},
            {QStringLiteral("seq"), 0},
        });
        state.handleWsFrame(QStringLiteral("task_output"), QJsonObject{
            {QStringLiteral("agent_id"), QStringLiteral("b-stream")},
            {QStringLiteral("task_id"), 42},
            {QStringLiteral("chunk"), chunk2},
            {QStringLiteral("done"), true},
            {QStringLiteral("seq"), 1},
        });
        // Trailing task_update carries status=completed, result_complete=false, and no result field.
        state.handleWsFrame(QStringLiteral("task_update"), QJsonObject{
            {QStringLiteral("agent_id"), QStringLiteral("b-stream")},
            {QStringLiteral("task_id"), 42},
            {QStringLiteral("task_type"), QStringLiteral("shell")},
            {QStringLiteral("status"), QStringLiteral("completed")},
            {QStringLiteral("command"), QStringLiteral("dir /s")},
            {QStringLiteral("result_complete"), false},
        });

        // Unsolicited base64-encoded shell_output frame for the same beacon.
        const QByteArray shellText("interactive-shell-line\n");
        state.handleWsFrame(QStringLiteral("shell_output"), QJsonObject{
            {QStringLiteral("agent_id"), QStringLiteral("b-stream")},
            {QStringLiteral("shell_id"), QStringLiteral("sh_7")},
            {QStringLiteral("data"), QString::fromLatin1(shellText.toBase64())},
            {QStringLiteral("encoding"), QStringLiteral("base64")},
        });

        term.flushOutputNow();

        auto* edit = term.findChild<QPlainTextEdit*>(QStringLiteral("terminalOutputView"));
        QVERIFY(edit != nullptr);
        const QString rendered = edit->toPlainText();
        QVERIFY(rendered.contains(QStringLiteral("stream-line-0-0123456789abcdef")));
        QVERIFY(rendered.contains(QStringLiteral("stream-line-239-0123456789abcdef")));
        QVERIFY(rendered.contains(QStringLiteral("interactive-shell-line")));
        QVERIFY(!rendered.contains(QStringLiteral("FOREIGN-STREAM-DATA")));
        QVERIFY(!rendered.contains(QStringLiteral("[任务 #42] 已完成")));
    }
};

QTEST_MAIN(TerminalWorkspaceTest)
#include "test_terminal_workspace.moc"
