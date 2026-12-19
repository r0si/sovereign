#include <QtTest/QtTest>

#include <QApplication>
#include <QBuffer>
#include <QCheckBox>
#include <QComboBox>
#include <QDateEdit>
#include <QHash>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QMouseEvent>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QSettings>
#include <QSignalSpy>
#include <QSpinBox>
#include <QStandardPaths>
#include <QTabWidget>
#include <QTableView>
#include <QTemporaryDir>
#include <QThread>
#include <QToolButton>
#include <QUrl>
#include <memory>

#include "core/app_state.h"
#include "core/models.h"
#include "net/transport_iface.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"
#include "ui/workspaces/beacon_manage_workspace.h"
#include "ui/workspaces/remote_desktop_workspace.h"
#include "ui/workspaces/workspace_window.h"
#include "ui/workspaces/screen_canvas_widget.h"

namespace {

struct RecordedReq {
    QString method;
    QString path;
    QJsonValue jsonBody;
    QByteArray rawBody;
    QString contentType;
};

class MockRemoteDesktopTransport : public zshell::net::TransportIface {
    Q_OBJECT
public:
    explicit MockRemoteDesktopTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }
    void login(const QString&, const QString&, zshell::net::ApiCallback) override {}

    void get(const QString& path, zshell::net::ApiCallback cb) override {
        requests.append({QStringLiteral("GET"), path, {}, {}, {}});
        if (path.contains(QLatin1String("/screenshot")) && !screenshotResponse.isEmpty()) {
            if (cb) cb(screenshotResponse, 200, {});
            return;
        }
        if (path.endsWith(QLatin1String("/config")) && !configResponse.isEmpty()) {
            if (cb) cb(configResponse, 200, {});
            return;
        }
        if (path.endsWith(QLatin1String("/token/list")) && !tokensResponse.isEmpty()) {
            if (cb) cb(tokensResponse, 200, {});
            return;
        }
        if (path.contains(QLatin1String("/timeline")) && !timelineResponse.isEmpty()) {
            if (cb) cb(timelineResponse, 200, {});
            return;
        }
        if (queuedGets.contains(path)) {
            const auto reply = queuedGets[path].takeFirst();
            if (cb) cb(reply.body, reply.status, reply.error);
            return;
        }
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
    }

    void postJson(const QString& path, const QJsonValue& body, zshell::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST"), path, body, {}, QStringLiteral("application/json")});
        if (queuedPosts.contains(path)) {
            const auto reply = queuedPosts[path].takeFirst();
            if (cb) cb(reply.body, reply.status, reply.error);
            return;
        }
        const int status = nextPostStatus;
        const QString error = nextPostError;
        nextPostStatus = 200;
        nextPostError.clear();
        if (cb) {
            if (status >= 400) {
                cb(QByteArrayLiteral("{\"error\":\"rejected\"}"), status, error);
            } else {
                cb(QByteArrayLiteral("{\"success\":true,\"data\":{\"active\":true,\"task_id\":99}}"), status, {});
            }
        }
    }

    void putJson(const QString& path, const QJsonValue& body, zshell::net::ApiCallback cb) override {
        requests.append({QStringLiteral("PUT"), path, body, {}, QStringLiteral("application/json")});
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
    }

    void deleteReq(const QString& path, zshell::net::ApiCallback cb) override {
        requests.append({QStringLiteral("DELETE"), path, {}, {}, {}});
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
    }

    void postRaw(const QString& path,
                 const QByteArray& data,
                 const QString& contentType,
                 zshell::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST"), path, {}, data, contentType});
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{\"task_id\":101}}"), 200, {});
    }

    QList<RecordedReq> requests;
    QByteArray screenshotResponse;
    QByteArray configResponse;
    QByteArray tokensResponse;
    QByteArray timelineResponse;
    int nextPostStatus = 200;
    QString nextPostError;
    struct Reply {
        QByteArray body;
        int status = 200;
        QString error;
    };
    QHash<QString, QList<Reply>> queuedPosts;
    QHash<QString, QList<Reply>> queuedGets;

private:
    QUrl m_baseUrl{QStringLiteral("http://127.0.0.1:8000")};
};

QByteArray makeSolidJpeg(const QColor& color, const QSize& size = QSize(32, 32)) {
    QImage img(size, QImage::Format_RGB32);
    img.fill(color);
    QByteArray bytes;
    QBuffer buf(&bytes);
    buf.open(QIODevice::WriteOnly);
    img.save(&buf, "JPEG", 95);
    return bytes;
}

zshell::core::Beacon makeTestBeacon() {
    zshell::core::Beacon b;
    b.id = QStringLiteral("b1");
    b.hostname = QStringLiteral("WIN-WS01");
    b.username = QStringLiteral("CORP\\alice");
    b.internalIp = QStringLiteral("10.10.1.25");
    b.os = QStringLiteral("windows");
    b.arch = QStringLiteral("amd64");
    b.status = QStringLiteral("online");
    b.sleepSec = 5;
    b.jitterPct = 10;
    return b;
}

} // namespace

class RemoteDesktopTest : public QObject {
    Q_OBJECT

private:
    std::unique_ptr<QTemporaryDir> m_settingsDir;

private slots:
    void initTestCase() {
        QStandardPaths::setTestModeEnabled(true);
        m_settingsDir = std::make_unique<QTemporaryDir>(
            QCoreApplication::applicationDirPath() + QStringLiteral("/rd-test-XXXXXX"));
        QVERIFY2(m_settingsDir->isValid(), qPrintable(m_settingsDir->errorString()));
        QSettings::setDefaultFormat(QSettings::IniFormat);
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, m_settingsDir->path());
        if (auto* app = qobject_cast<QApplication*>(QCoreApplication::instance())) {
            zshell::theme::applyLightTheme(*app);
        }
    }

    void cleanupTestCase() {
        m_settingsDir.reset();
    }

    void coordinateMappingHandlesLetterboxing() {
        using zshell::ui::mapWidgetPointToRemote;

        // Invalid / empty sizes return nullopt.
        QVERIFY(!mapWidgetPointToRemote(QPointF(10, 10), QSize(0, 800), QSize(1920, 1080)).has_value());
        QVERIFY(!mapWidgetPointToRemote(QPointF(10, 10), QSize(1000, 800), QSize(0, 1080)).has_value());

        // 1920x1080 inside 1000x800: content rect is 1000 x 562.5 centered vertically at y = 118.75..681.25.
        const auto center = mapWidgetPointToRemote(QPointF(500.0, 400.0), QSize(1000, 800), QSize(1920, 1080));
        QVERIFY(center.has_value());
        QCOMPARE(*center, QPoint(960, 540));

        // Top and bottom letterbox margins must return std::nullopt.
        QVERIFY(!mapWidgetPointToRemote(QPointF(500.0, 10.0), QSize(1000, 800), QSize(1920, 1080)).has_value());
        QVERIFY(!mapWidgetPointToRemote(QPointF(500.0, 790.0), QSize(1000, 800), QSize(1920, 1080)).has_value());

        // Exact corners of content rect map to (0, 0) and (1919, 1079).
        const auto topLeft = mapWidgetPointToRemote(QPointF(0.0, 118.75), QSize(1000, 800), QSize(1920, 1080));
        QVERIFY(topLeft.has_value());
        QCOMPARE(*topLeft, QPoint(0, 0));

        const auto bottomRight = mapWidgetPointToRemote(QPointF(1000.0, 681.25), QSize(1000, 800), QSize(1920, 1080));
        QVERIFY(bottomRight.has_value());
        QCOMPARE(*bottomRight, QPoint(1919, 1079));

        // Pillarboxing check: 500x500 remote inside 1000x500 widget -> x = 250..750.
        QVERIFY(!mapWidgetPointToRemote(QPointF(100.0, 250.0), QSize(1000, 500), QSize(500, 500)).has_value());
        QVERIFY(!mapWidgetPointToRemote(QPointF(900.0, 250.0), QSize(1000, 500), QSize(500, 500)).has_value());
        const auto pillarCenter = mapWidgetPointToRemote(QPointF(500.0, 250.0), QSize(1000, 500), QSize(500, 500));
        QVERIFY(pillarCenter.has_value());
        QCOMPARE(*pillarCenter, QPoint(250, 250));
    }

    void latestFrameWinsDropsStaleFrames() {
        QThread workerThread;
        auto* worker = new zshell::ui::JpegDecodeWorker();
        worker->moveToThread(&workerThread);
        workerThread.start();

        QSignalSpy decodedSpy(worker, &zshell::ui::JpegDecodeWorker::frameDecoded);
        worker->setPaused(true);

        const QList<QColor> colors{
            QColor(240, 20, 20),
            QColor(220, 120, 20),
            QColor(220, 220, 20),
            QColor(120, 220, 20),
            QColor(20, 240, 20),
            QColor(20, 220, 120),
            QColor(20, 220, 220),
            QColor(20, 120, 220),
            QColor(180, 20, 220),
            QColor(10, 40, 245), // 10th frame: strongly blue
        };

        for (const QColor& c : colors) {
            worker->submitFrame(makeSolidJpeg(c));
        }

        QVERIFY(worker->droppedCount() > 0);
        QCOMPARE(worker->droppedCount(), 9);

        worker->setPaused(false);
        QTRY_COMPARE_WITH_TIMEOUT(decodedSpy.count(), 1, 3000);
        QCOMPARE(worker->decodedCount(), 1);

        const QImage img = decodedSpy.at(0).at(0).value<QImage>();
        QVERIFY(!img.isNull());
        const QColor px = img.pixelColor(img.width() / 2, img.height() / 2);
        QVERIFY2(px.blue() > 200 && px.red() < 50 && px.green() < 80,
                 qPrintable(QStringLiteral("Expected 10th blue frame, got rgb(%1,%2,%3)")
                                .arg(px.red())
                                .arg(px.green())
                                .arg(px.blue())));

        workerThread.requestInterruption();
        workerThread.quit();
        workerThread.wait();
        delete worker;
    }

    void screenCanvasRendersAndGatedInteractiveInput() {
        zshell::ui::ScreenCanvasWidget canvas;
        canvas.resize(640, 480);
        canvas.show();
        QVERIFY(QTest::qWaitForWindowExposed(&canvas));

        QSignalSpy mouseSpy(&canvas, &zshell::ui::ScreenCanvasWidget::remoteMouseEvent);
        QSignalSpy keySpy(&canvas, &zshell::ui::ScreenCanvasWidget::remoteKeyEvent);

        canvas.submitJpegFrame(makeSolidJpeg(QColor(20, 180, 60), QSize(1920, 1080)));
        QTRY_VERIFY_WITH_TIMEOUT(!canvas.currentFrame().isNull(), 3000);
        QCOMPARE(canvas.remoteSize(), QSize(1920, 1080));

        const QPoint centerPt(canvas.width() / 2, canvas.height() / 2);
        const QPoint letterboxTopPt(canvas.width() / 2, 5);

        // Interactive disabled: mouse/key events must NOT emit.
        QTest::mouseClick(&canvas, Qt::LeftButton, Qt::NoModifier, centerPt);
        QTest::keyClick(&canvas, Qt::Key_A);
        QCOMPARE(mouseSpy.count(), 0);
        QCOMPARE(keySpy.count(), 0);

        // Enable interactive mode: letterbox margin click must NOT emit, center click MUST emit (960, 540).
        canvas.setInteractiveInputEnabled(true);
        QTest::mouseClick(&canvas, Qt::LeftButton, Qt::NoModifier, letterboxTopPt);
        QCOMPARE(mouseSpy.count(), 0);

        QTest::mouseClick(&canvas, Qt::LeftButton, Qt::NoModifier, centerPt);
        QVERIFY(mouseSpy.count() >= 1);
        QCOMPARE(mouseSpy.at(0).at(1).toInt(), 960);
        QCOMPARE(mouseSpy.at(0).at(2).toInt(), 540);

        QTest::keyClick(&canvas, Qt::Key_Return);
        QVERIFY(keySpy.count() >= 1);
    }

    void remoteDesktopWorkspaceStartPollWsInputAndSave() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        const QByteArray jpegBytes = makeSolidJpeg(QColor(30, 160, 220), QSize(640, 360));
        const QJsonObject ssResp{
            {QStringLiteral("success"), true},
            {QStringLiteral("data"), QJsonObject{
                {QStringLiteral("image"), QStringLiteral("data:image/jpeg;base64,") + QString::fromLatin1(jpegBytes.toBase64())},
                {QStringLiteral("width"), 640},
                {QStringLiteral("height"), 360},
                {QStringLiteral("capture_id"), QStringLiteral("cap-1")},
            }},
        };
        api.screenshotResponse = QJsonDocument(ssResp).toJson(QJsonDocument::Compact);

        zshell::ui::RemoteDesktopWorkspace ws(makeTestBeacon(), &state, &api);
        ws.resize(900, 620);
        ws.show();
        QVERIFY(QTest::qWaitForWindowExposed(&ws));

        auto* startBtn = ws.findChild<QPushButton*>(QStringLiteral("screenStartBtn"));
        auto* stopBtn = ws.findChild<QPushButton*>(QStringLiteral("screenStopBtn"));
        auto* onceBtn = ws.findChild<QPushButton*>(QStringLiteral("screenSnapshotBtn"));
        auto* inputToggle = ws.findChild<QToolButton*>(QStringLiteral("screenInputToggleBtn"));
        auto* canvas = ws.findChild<zshell::ui::ScreenCanvasWidget*>(QStringLiteral("screenCanvas"));
        QVERIFY(startBtn && stopBtn && onceBtn && inputToggle && canvas);

        // Start monitoring -> POST /agents/b1/screen/start + polls GET /agents/b1/screenshot?format=json
        startBtn->click();
        bool sawStart = false;
        bool sawPoll = false;
        for (const auto& req : api.requests) {
            if (req.method == QLatin1String("POST") && req.path == QLatin1String("/agents/b1/screen/start")) {
                sawStart = true;
                QVERIFY(req.jsonBody.toObject().value(QStringLiteral("interval")).isString());
                QVERIFY(req.jsonBody.toObject().value(QStringLiteral("quality")).isString());
            }
            if (req.method == QLatin1String("GET") && req.path.startsWith(QLatin1String("/agents/b1/screenshot"))) {
                sawPoll = true;
            }
        }
        QVERIFY(sawStart);
        QVERIFY(sawPoll);
        QTRY_COMPARE_WITH_TIMEOUT(canvas->remoteSize(), QSize(640, 360), 3000);

        // WS screen_frame pushes a new frame directly.
        const QByteArray wsFrameBytes = makeSolidJpeg(QColor(230, 50, 50), QSize(800, 600));
        state.handleWsFrame(QStringLiteral("screen_frame"), QJsonObject{
            {QStringLiteral("agent_id"), QStringLiteral("b1")},
            {QStringLiteral("data"), QString::fromLatin1(wsFrameBytes.toBase64())},
        });
        QTRY_COMPARE_WITH_TIMEOUT(canvas->remoteSize(), QSize(800, 600), 3000);

        // Save screenshot to temp file.
        const QString outPath = m_settingsDir->path() + QStringLiteral("/saved-cap.png");
        QString saveErr;
        QVERIFY2(ws.saveScreenshotToFile(outPath, &saveErr), qPrintable(saveErr));
        QVERIFY(QFile::exists(outPath));
        QImage reloaded(outPath);
        QCOMPARE(reloaded.size(), QSize(800, 600));

        // Toggle interactive input ON and click canvas center -> POST /api/agents/b1/input.
        inputToggle->click();
        QVERIFY(canvas->interactiveInputEnabled());
        const QPoint center = canvas->rect().center();
        QTest::mouseClick(canvas, Qt::LeftButton, Qt::NoModifier, center);
        bool sawInput = false;
        for (const auto& req : api.requests) {
            if (req.method == QLatin1String("POST") && req.path == QLatin1String("/api/agents/b1/input")) {
                sawInput = true;
            }
        }
        QVERIFY(sawInput);

        // Stop monitoring -> POST /agents/b1/screen/stop
        stopBtn->click();
        bool sawStop = false;
        for (const auto& req : api.requests) {
            if (req.method == QLatin1String("POST") && req.path == QLatin1String("/agents/b1/screen/stop")) {
                sawStop = true;
            }
        }
        QVERIFY(sawStop);
    }

    void remoteDesktopWorkspaceSendsRemoteMessage() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        zshell::ui::RemoteDesktopWorkspace ws(makeTestBeacon(), &state, &api);
        ws.resize(900, 620);
        ws.show();
        QVERIFY(QTest::qWaitForWindowExposed(&ws));

        auto* textEdit = ws.findChild<QPlainTextEdit*>(QStringLiteral("screenMessageTextEdit"));
        auto* titleEdit = ws.findChild<QLineEdit*>(QStringLiteral("screenMessageTitleEdit"));
        auto* sendBtn = ws.findChild<QPushButton*>(QStringLiteral("screenMessageSendBtn"));
        auto* status = ws.findChild<QLabel*>(QStringLiteral("screenMessageStatus"));
        auto* banner = ws.findChild<QFrame*>(QStringLiteral("screenErrorBanner"));
        QVERIFY(textEdit && titleEdit && sendBtn && status && banner);

        auto countMessagePosts = [&api]() {
            int n = 0;
            for (const auto& req : api.requests) {
                if (req.method == QLatin1String("POST") && req.path == QLatin1String("/agents/b1/remote_message")) n++;
            }
            return n;
        };
        auto lastMessageBody = [&api]() {
            QJsonObject body;
            for (const auto& req : api.requests) {
                if (req.method == QLatin1String("POST") && req.path == QLatin1String("/agents/b1/remote_message")) {
                    body = req.jsonBody.toObject();
                }
            }
            return body;
        };

        // Empty text is refused locally: no POST, banner visible, status explains why.
        sendBtn->click();
        QCOMPARE(countMessagePosts(), 0);
        QVERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("为空")));

        // A message with an optional title posts JSON text + title; the text box
        // clears after success and the status reflects submission.
        const QString notice = QStringLiteral("请立即重启电脑完成安全更新 | 不要关闭窗口");
        titleEdit->setText(QStringLiteral("IT 通知"));
        textEdit->setPlainText(notice);
        sendBtn->click();
        QCOMPARE(countMessagePosts(), 1);
        const QJsonObject sent = lastMessageBody();
        QCOMPARE(sent.value(QStringLiteral("text")).toString(), notice);
        QCOMPARE(sent.value(QStringLiteral("title")).toString(), QStringLiteral("IT 通知"));
        QTRY_VERIFY(status->text().contains(QStringLiteral("已提交")));
        QVERIFY(textEdit->toPlainText().isEmpty());
        QVERIFY(banner->isHidden());

        // Without a title, only text travels (the server defaults the title).
        titleEdit->clear();
        textEdit->setPlainText(QStringLiteral("第二条通知"));
        sendBtn->click();
        QCOMPARE(countMessagePosts(), 2);
        const QJsonObject sentNoTitle = lastMessageBody();
        QCOMPARE(sentNoTitle.value(QStringLiteral("text")).toString(), QStringLiteral("第二条通知"));
        QVERIFY(!sentNoTitle.contains(QStringLiteral("title")));

        // Over-long text (>1024 UTF-8 bytes) is refused before any request.
        textEdit->setPlainText(QString(1100, QChar('A')));
        sendBtn->click();
        QCOMPARE(countMessagePosts(), 2);
        QVERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("超限")));

        // Title >128 bytes is refused as well.
        textEdit->setPlainText(QStringLiteral("正文"));
        titleEdit->setText(QString(140, QChar('T')));
        sendBtn->click();
        QCOMPARE(countMessagePosts(), 2);
        QVERIFY(status->text().contains(QStringLiteral("标题超限")));

        // Server-side rejection (e.g. 403 agents:write missing) surfaces the
        // banner and leaves the draft in place instead of clearing it.
        titleEdit->clear();
        textEdit->setPlainText(QStringLiteral("需要重发的通知"));
        api.nextPostStatus = 403;
        api.nextPostError = QStringLiteral("Forbidden");
        sendBtn->click();
        QCOMPARE(countMessagePosts(), 3);
        QTRY_VERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("发送失败")));
        QCOMPARE(textEdit->toPlainText(), QStringLiteral("需要重发的通知"));
        QVERIFY(sendBtn->isEnabled());
    }

    void remoteDesktopWorkspaceRemoteChatSession() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        const QString chatPath = QStringLiteral("/agents/b1/remote_chat");
        auto taskReply = [](const QString& taskId) {
            QJsonObject body{{QStringLiteral("success"), true},
                             {QStringLiteral("data"), QJsonObject{{QStringLiteral("task_id"), taskId}}}};
            return MockRemoteDesktopTransport::Reply{QJsonDocument(body).toJson(QJsonDocument::Compact), 200, {}};
        };
        auto statusReply = [](const QString& status, const QString& result, const QString& err = {}) {
            QJsonObject data{{QStringLiteral("id"), 11},
                             {QStringLiteral("status"), status},
                             {QStringLiteral("result"), result}};
            if (!err.isEmpty()) data.insert(QStringLiteral("error"), err);
            QJsonObject body{{QStringLiteral("success"), true}, {QStringLiteral("data"), data}};
            return MockRemoteDesktopTransport::Reply{QJsonDocument(body).toJson(QJsonDocument::Compact), 200, {}};
        };

        zshell::ui::RemoteDesktopWorkspace ws(makeTestBeacon(), &state, &api);
        ws.resize(1200, 760);
        ws.show();
        QVERIFY(QTest::qWaitForWindowExposed(&ws));

        auto* openBtn = ws.findChild<QPushButton*>(QStringLiteral("screenChatOpenBtn"));
        auto* sendBtn = ws.findChild<QPushButton*>(QStringLiteral("screenChatSendBtn"));
        auto* closeBtn = ws.findChild<QPushButton*>(QStringLiteral("screenChatCloseBtn"));
        auto* lockCheck = ws.findChild<QCheckBox*>(QStringLiteral("screenChatLockCheck"));
        auto* sessionEdit = ws.findChild<QLineEdit*>(QStringLiteral("screenChatSessionEdit"));
        auto* inputEdit = ws.findChild<QLineEdit*>(QStringLiteral("screenChatInputEdit"));
        auto* transcript = ws.findChild<QPlainTextEdit*>(QStringLiteral("screenChatTranscript"));
        auto* status = ws.findChild<QLabel*>(QStringLiteral("screenChatStatus"));
        auto* banner = ws.findChild<QFrame*>(QStringLiteral("screenErrorBanner"));
        QVERIFY(openBtn && sendBtn && closeBtn && lockCheck && sessionEdit && inputEdit && transcript && status && banner);
        QVERIFY(openBtn->isEnabled());
        QVERIFY(!sendBtn->isEnabled());
        QVERIFY(!closeBtn->isEnabled());
        QVERIFY(transcript->isReadOnly());
        QVERIFY(!ws.isChatActive());
        QVERIFY(ws.chatSessionId().isEmpty());
        QCOMPARE(ws.chatStatusText(), QStringLiteral("未打开"));

        auto chatPosts = [&api, &chatPath]() {
            QList<QJsonObject> out;
            for (const auto& req : api.requests) {
                if (req.method == QLatin1String("POST") && req.path == chatPath) {
                    out.append(req.jsonBody.toObject());
                }
            }
            return out;
        };
        auto taskGets = [&api](const QString& path) {
            int n = 0;
            for (const auto& req : api.requests) {
                if (req.method == QLatin1String("GET") && req.path == path) n++;
            }
            return n;
        };

        // Send/close while no session is open are local no-ops.
        sendBtn->click();
        closeBtn->click();
        QCOMPARE(chatPosts().size(), 0);

        // Open with lock mode: POST body {op:"open", lock:true}; task 21 is polled
        // while "running", then completed with the agent's "id=chat-…" output.
        lockCheck->setChecked(true);
        const QString chatId = QStringLiteral("chat-0123456789abcdef");
        const QString openOutput = QStringLiteral("chat opened: id=%1\nwindow=520x360 topmost window\ntitle=\"Zshell Operator Chat\"").arg(chatId);
        api.queuedPosts[chatPath] = {taskReply(QStringLiteral("21"))};
        api.queuedGets[QStringLiteral("/agents/b1/tasks/21")] = {
            statusReply(QStringLiteral("running"), QString()),
            statusReply(QStringLiteral("completed"), openOutput),
        };
        openBtn->click();
        QCOMPARE(chatPosts().size(), 1);
        QCOMPARE(chatPosts().last().value(QStringLiteral("op")).toString(), QStringLiteral("open"));
        QVERIFY(chatPosts().last().value(QStringLiteral("lock")).toBool());
        QVERIFY(!openBtn->isEnabled());
        QVERIFY(status->text().contains(QStringLiteral("21")));
        QTRY_VERIFY(ws.isChatActive());
        QCOMPARE(ws.chatSessionId(), chatId);
        QCOMPARE(sessionEdit->text(), chatId);
        QVERIFY(ws.chatStatusText().contains(QStringLiteral("已打开")));
        QVERIFY(sendBtn->isEnabled());
        QVERIFY(closeBtn->isEnabled());
        QVERIFY(transcript->toPlainText().contains(QStringLiteral("chat opened")));
        QVERIFY(taskGets(QStringLiteral("/agents/b1/tasks/21")) >= 2);

        // Empty text is refused locally before any POST.
        inputEdit->setText(QStringLiteral("   "));
        sendBtn->click();
        QCOMPARE(chatPosts().size(), 1);
        QVERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("为空")));

        // Over-long text (>1024 bytes) is refused locally too.
        inputEdit->setText(QString(1100, QChar('x')));
        sendBtn->click();
        QCOMPARE(chatPosts().size(), 1);
        QVERIFY(status->text().contains(QStringLiteral("超限")));

        // Send with a pipe in the text: POST {op:"send", session_id, text};
        // task 22 completes with replies that get appended to the transcript.
        const QString line = QStringLiteral("hello | there");
        const QString sendOutput = QStringLiteral("delivered to chat session %1; replies (1):\n  user: hi back").arg(chatId);
        api.queuedPosts[chatPath] = {taskReply(QStringLiteral("22"))};
        api.queuedGets[QStringLiteral("/agents/b1/tasks/22")] = {
            statusReply(QStringLiteral("completed"), sendOutput),
        };
        inputEdit->setText(line);
        sendBtn->click();
        QCOMPARE(chatPosts().size(), 2);
        const QJsonObject sendPayload = chatPosts().last();
        QCOMPARE(sendPayload.value(QStringLiteral("op")).toString(), QStringLiteral("send"));
        QCOMPARE(sendPayload.value(QStringLiteral("session_id")).toString(), chatId);
        QCOMPARE(sendPayload.value(QStringLiteral("text")).toString(), line);
        QVERIFY(ws.isChatActive());
        // Task 22 completes asynchronously on the 700 ms poll timer: the input
        // clears, the reply lands in the transcript, and controls re-enable.
        QTRY_VERIFY(inputEdit->text().isEmpty());
        QTRY_VERIFY(transcript->toPlainText().contains(QStringLiteral("user: hi back")));
        QVERIFY(transcript->toPlainText().contains(QStringLiteral("[我方] ") + line));
        QTRY_VERIFY(status->text().contains(QStringLiteral("已送达")));
        QTRY_VERIFY(sendBtn->isEnabled());

        // Failed task (agent says the window was closed): the session stays
        // flagged so the operator can close it explicitly; banner shows reason.
        api.queuedPosts[chatPath] = {taskReply(QStringLiteral("23"))};
        api.queuedGets[QStringLiteral("/agents/b1/tasks/23")] = {
            statusReply(QStringLiteral("failed"), QString(), QStringLiteral("remote_chat_send: chat session is closed")),
        };
        inputEdit->setText(QStringLiteral("again"));
        sendBtn->click();
        QTRY_VERIFY_WITH_TIMEOUT(status->text().contains(QStringLiteral("失败")), 5000);
        QVERIFY(!banner->isHidden());
        QVERIFY(transcript->toPlainText().contains(QStringLiteral("chat session is closed")));
        QVERIFY(ws.isChatActive());

        // Close posts {op:"close", session_id} and clears the active session.
        api.queuedPosts[chatPath] = {taskReply(QStringLiteral("24"))};
        api.queuedGets[QStringLiteral("/agents/b1/tasks/24")] = {
            statusReply(QStringLiteral("completed"),
                        QStringLiteral("chat closed: id=%1\nclosed_by=operator_closed\ntranscript (2 lines):\n  operator: hello | there\n  user: hi back").arg(chatId)),
        };
        closeBtn->click();
        QCOMPARE(chatPosts().size(), 4);
        const QJsonObject closePayload = chatPosts().last();
        QCOMPARE(closePayload.value(QStringLiteral("op")).toString(), QStringLiteral("close"));
        QCOMPARE(closePayload.value(QStringLiteral("session_id")).toString(), chatId);
        QTRY_VERIFY(!ws.isChatActive());
        QVERIFY(status->text().contains(QStringLiteral("已关闭")));
        QVERIFY(openBtn->isEnabled());
        QVERIFY(!sendBtn->isEnabled());
        QVERIFY(!closeBtn->isEnabled());
        QVERIFY(transcript->toPlainText().contains(QStringLiteral("closed_by=operator_closed")));

        // Open failure from the server (e.g. 403 missing agents:write) surfaces
        // the banner and leaves the controls idle for retry.
        api.queuedPosts[chatPath] = {MockRemoteDesktopTransport::Reply{
            QByteArrayLiteral("{\"error\":\"Forbidden\"}"), 403, QStringLiteral("Forbidden")}};
        openBtn->click();
        QTRY_VERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("打开交谈窗口失败")));
        QVERIFY(!ws.isChatActive());
        QVERIFY(openBtn->isEnabled());
        QVERIFY(!sendBtn->isEnabled());
        QVERIFY(!ws.isMonitoring());
    }

    void remoteDesktopWorkspaceHiddenDesktopSession() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        zshell::ui::RemoteDesktopWorkspace ws(makeTestBeacon(), &state, &api);
        ws.resize(1200, 660);
        ws.show();
        QVERIFY(QTest::qWaitForWindowExposed(&ws));

        auto* startBtn = ws.findChild<QPushButton*>(QStringLiteral("screenHiddenStartBtn"));
        auto* stopBtn = ws.findChild<QPushButton*>(QStringLiteral("screenHiddenStopBtn"));
        auto* programEdit = ws.findChild<QLineEdit*>(QStringLiteral("screenHiddenProgramEdit"));
        auto* argsEdit = ws.findChild<QLineEdit*>(QStringLiteral("screenHiddenArgsEdit"));
        auto* idEdit = ws.findChild<QLineEdit*>(QStringLiteral("screenHiddenDesktopIdEdit"));
        auto* status = ws.findChild<QLabel*>(QStringLiteral("screenHiddenStatus"));
        auto* banner = ws.findChild<QFrame*>(QStringLiteral("screenErrorBanner"));
        QVERIFY(startBtn && stopBtn && programEdit && argsEdit && idEdit && status && banner);
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        QVERIFY(!ws.isHiddenDesktopActive());
        QCOMPARE(ws.hiddenDesktopStatusText(), QStringLiteral("未启动"));

        auto hiddenPosts = [&api]() {
            QList<QJsonObject> out;
            for (const auto& req : api.requests) {
                if (req.method == QLatin1String("POST") && req.path == QLatin1String("/agents/b1/hidden_desktop")) {
                    out.append(req.jsonBody.toObject());
                }
            }
            return out;
        };

        // Stop while idle is a local no-op.
        stopBtn->click();
        QCOMPARE(hiddenPosts().size(), 0);

        // Invalid program names (shell metacharacters) are refused locally.
        programEdit->setText(QStringLiteral("explorer.exe | calc.exe"));
        startBtn->click();
        QCOMPARE(hiddenPosts().size(), 0);
        QVERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("程序无效")));
        QVERIFY(!ws.isHiddenDesktopActive());

        // Args with a newline are refused locally as well.
        programEdit->setText(QStringLiteral("explorer.exe"));
        argsEdit->setText(QStringLiteral("line1\nline2"));
        startBtn->click();
        QCOMPARE(hiddenPosts().size(), 0);
        QVERIFY(status->text().contains(QStringLiteral("参数无效")));

        // Valid start: explicit program + args travel in the JSON body.
        argsEdit->setText(QStringLiteral("/root,C:\\Work"));
        startBtn->click();
        QCOMPARE(hiddenPosts().size(), 1);
        const QJsonObject startPayload = hiddenPosts().last();
        QCOMPARE(startPayload.value(QStringLiteral("op")).toString(), QStringLiteral("start"));
        QCOMPARE(startPayload.value(QStringLiteral("program")).toString(), QStringLiteral("explorer.exe"));
        QCOMPARE(startPayload.value(QStringLiteral("args")).toString(), QStringLiteral("/root,C:\\Work"));
        QVERIFY(ws.isHiddenDesktopActive());
        QVERIFY(!startBtn->isEnabled());
        QVERIFY(stopBtn->isEnabled());
        QVERIFY(ws.hiddenDesktopStatusText().contains(QStringLiteral("已启动")));
        QVERIFY(banner->isHidden());
        QVERIFY(!ws.isMonitoring());

        // A second start while active is ignored locally.
        startBtn->click();
        QCOMPARE(hiddenPosts().size(), 1);

        // Stop without an id asks the agent to tear down the active desktop.
        stopBtn->click();
        QCOMPARE(hiddenPosts().size(), 2);
        const QJsonObject stopPayload = hiddenPosts().last();
        QCOMPARE(stopPayload.value(QStringLiteral("op")).toString(), QStringLiteral("stop"));
        QVERIFY(!stopPayload.contains(QStringLiteral("desktop_id")));
        QVERIFY(!ws.isHiddenDesktopActive());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        QVERIFY(status->text().contains(QStringLiteral("已停止")));

        // Empty program falls back to explorer.exe in the payload.
        programEdit->clear();
        argsEdit->clear();
        startBtn->click();
        QCOMPARE(hiddenPosts().size(), 3);
        const QJsonObject defaultStart = hiddenPosts().last();
        QCOMPARE(defaultStart.value(QStringLiteral("program")).toString(), QStringLiteral("explorer.exe"));
        QCOMPARE(defaultStart.value(QStringLiteral("args")).toString(), QString());
        QVERIFY(ws.isHiddenDesktopActive());

        // A stop id must look like hd-N; a bad id is refused without a POST.
        idEdit->setText(QStringLiteral("hd-x"));
        stopBtn->click();
        QCOMPARE(hiddenPosts().size(), 3);
        QVERIFY(!banner->isHidden());
        QVERIFY(status->text().contains(QStringLiteral("无效")));
        QVERIFY(ws.isHiddenDesktopActive());
        QVERIFY(stopBtn->isEnabled());

        // A valid hd-N travels as desktop_id.
        idEdit->setText(QStringLiteral("hd-12"));
        stopBtn->click();
        QCOMPARE(hiddenPosts().size(), 4);
        const QJsonObject idStop = hiddenPosts().last();
        QCOMPARE(idStop.value(QStringLiteral("op")).toString(), QStringLiteral("stop"));
        QCOMPARE(idStop.value(QStringLiteral("desktop_id")).toString(), QStringLiteral("hd-12"));
        QVERIFY(!ws.isHiddenDesktopActive());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        idEdit->clear();

        // A synchronous 409/400 on start keeps the idle state and shows the banner.
        api.nextPostStatus = 409;
        api.nextPostError = QStringLiteral("Conflict");
        startBtn->click();
        QCOMPARE(hiddenPosts().size(), 5);
        QTRY_VERIFY(!banner->isHidden());
        QVERIFY(!ws.isHiddenDesktopActive());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        QVERIFY(status->text().contains(QStringLiteral("启动隐藏桌面失败")));

        // A rejected stop keeps the session active so it can be retried.
        startBtn->click();
        QVERIFY(ws.isHiddenDesktopActive());
        api.nextPostStatus = 500;
        api.nextPostError = QStringLiteral("server error");
        stopBtn->click();
        QCOMPARE(hiddenPosts().size(), 7);
        QTRY_VERIFY(!banner->isHidden());
        QVERIFY(ws.isHiddenDesktopActive());
        QVERIFY(stopBtn->isEnabled());
        QVERIFY(!startBtn->isEnabled());
        QVERIFY(status->text().contains(QStringLiteral("停止隐藏桌面失败")));
        // Retrying succeeds and returns to idle.
        stopBtn->click();
        QCOMPARE(hiddenPosts().size(), 8);
        QVERIFY(!ws.isHiddenDesktopActive());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());

        // Hidden desktop controls never start or stop the snapshot monitor.
        QVERIFY(!ws.isMonitoring());
        for (const auto& req : api.requests) {
            QVERIFY(req.path != QLatin1String("/agents/b1/screen/start"));
        }
    }

    void remoteDesktopWorkspaceRecordsScreen() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        zshell::ui::RemoteDesktopWorkspace ws(makeTestBeacon(), &state, &api);
        ws.resize(1100, 640);
        ws.show();
        QVERIFY(QTest::qWaitForWindowExposed(&ws));

        auto* startBtn = ws.findChild<QPushButton*>(QStringLiteral("screenRecordStartBtn"));
        auto* stopBtn = ws.findChild<QPushButton*>(QStringLiteral("screenRecordStopBtn"));
        auto* status = ws.findChild<QLabel*>(QStringLiteral("screenRecordStatus"));
        auto* banner = ws.findChild<QFrame*>(QStringLiteral("screenErrorBanner"));
        QVERIFY(startBtn && stopBtn && status && banner);
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        QVERIFY(!ws.isRecording());
        QCOMPARE(ws.recordStatusText(), QStringLiteral("未录制"));
        QVERIFY(status->text().contains(QStringLiteral("未录制")));

        auto recordPosts = [&api]() {
            QList<QJsonObject> out;
            for (const auto& req : api.requests) {
                if (req.method == QLatin1String("POST") && req.path == QLatin1String("/agents/b1/screen_record")) {
                    out.append(req.jsonBody.toObject());
                }
            }
            return out;
        };

        // Stop is a no-op while idle: nothing is posted.
        stopBtn->click();
        QCOMPARE(recordPosts().size(), 0);

        // Start posts the server-accepted defaults; success flips the buttons
        // and the recording flag, and does not start snapshot monitoring.
        startBtn->click();
        QCOMPARE(recordPosts().size(), 1);
        const QJsonObject startPayload = recordPosts().last();
        QCOMPARE(startPayload.value(QStringLiteral("op")).toString(), QStringLiteral("start"));
        QCOMPARE(startPayload.value(QStringLiteral("display")).toInt(), 0);
        QCOMPARE(startPayload.value(QStringLiteral("fps")).toInt(), 15);
        QCOMPARE(startPayload.value(QStringLiteral("max_seconds")).toInt(), 600);
        QCOMPARE(startPayload.value(QStringLiteral("format")).toString(), QStringLiteral("mp4"));
        QVERIFY(ws.isRecording());
        QVERIFY(!startBtn->isEnabled());
        QVERIFY(stopBtn->isEnabled());
        QVERIFY(ws.recordStatusText().contains(QStringLiteral("录制中")));
        QVERIFY(!ws.isMonitoring());
        QVERIFY(banner->isHidden());

        // A second start while recording is ignored locally.
        startBtn->click();
        QCOMPARE(recordPosts().size(), 1);

        // Stop posts op=stop only and returns to the idle button state.
        stopBtn->click();
        QCOMPARE(recordPosts().size(), 2);
        const QJsonObject stopPayload = recordPosts().last();
        QCOMPARE(stopPayload.value(QStringLiteral("op")).toString(), QStringLiteral("stop"));
        QVERIFY(!stopPayload.contains(QStringLiteral("fps")));
        QVERIFY(!stopPayload.contains(QStringLiteral("max_seconds")));
        QVERIFY(!ws.isRecording());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        QVERIFY(ws.recordStatusText().contains(QStringLiteral("已停止")));

        // A server rejection on start (e.g. agent lacks ffmpeg -> failed task is
        // async, but a synchronous 400/403 is possible) keeps the idle state
        // and surfaces the banner; recording stays false.
        api.nextPostStatus = 400;
        api.nextPostError = QStringLiteral("Bad Request");
        startBtn->click();
        QCOMPARE(recordPosts().size(), 3);
        QTRY_VERIFY(!banner->isHidden());
        QVERIFY(!ws.isRecording());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
        QVERIFY(status->text().contains(QStringLiteral("开始录屏失败")));

        // A rejected stop leaves the recording flag and the stop button live so
        // the operator can retry without losing the agent-side recording.
        startBtn->click();
        QVERIFY(ws.isRecording());
        api.nextPostStatus = 500;
        api.nextPostError = QStringLiteral("server error");
        stopBtn->click();
        QCOMPARE(recordPosts().size(), 5);
        QTRY_VERIFY(!banner->isHidden());
        QVERIFY(ws.isRecording());
        QVERIFY(stopBtn->isEnabled());
        QVERIFY(!startBtn->isEnabled());
        QVERIFY(status->text().contains(QStringLiteral("停止录屏失败")));
        // Retry succeeds and returns to idle.
        stopBtn->click();
        QCOMPARE(recordPosts().size(), 6);
        QVERIFY(!ws.isRecording());
        QVERIFY(startBtn->isEnabled());
        QVERIFY(!stopBtn->isEnabled());
    }

    void beaconManageWorkspaceCoversFiveTabs() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        api.configResponse = QJsonDocument(QJsonObject{
            {QStringLiteral("success"), true},
            {QStringLiteral("data"), QJsonObject{
                {QStringLiteral("agent_id"), QStringLiteral("b1")},
                {QStringLiteral("effective"), QJsonObject{
                    {QStringLiteral("sleep"), 15},
                    {QStringLiteral("jitter"), 25},
                }},
            }},
        }).toJson(QJsonDocument::Compact);

        api.tokensResponse = QJsonDocument(QJsonObject{
            {QStringLiteral("success"), true},
            {QStringLiteral("data"), QJsonArray{
                QJsonObject{
                    {QStringLiteral("id"), 7},
                    {QStringLiteral("pid"), 1024},
                    {QStringLiteral("process_name"), QStringLiteral("winlogon.exe")},
                    {QStringLiteral("domain"), QStringLiteral("NT AUTHORITY")},
                    {QStringLiteral("username"), QStringLiteral("SYSTEM")},
                    {QStringLiteral("integrity"), QStringLiteral("System")},
                    {QStringLiteral("source"), QStringLiteral("steal")},
                    {QStringLiteral("active"), true},
                },
            }},
        }).toJson(QJsonDocument::Compact);

        api.timelineResponse = QJsonDocument(QJsonObject{
            {QStringLiteral("success"), true},
            {QStringLiteral("data"), QJsonObject{
                {QStringLiteral("total"), 3},
                {QStringLiteral("events"), QJsonArray{
                    QJsonObject{
                        {QStringLiteral("time"), QStringLiteral("2026-12-17T03:00:00Z")},
                        {QStringLiteral("kind"), QStringLiteral("task")},
                        {QStringLiteral("type"), QStringLiteral("shell")},
                        {QStringLiteral("title"), QStringLiteral("whoami")},
                        {QStringLiteral("status"), QStringLiteral("completed")},
                    },
                }},
            }},
        }).toJson(QJsonDocument::Compact);

        zshell::ui::BeaconManageWorkspace manage(makeTestBeacon(), &state, &api);
        auto* tabs = manage.findChild<QTabWidget*>(QStringLiteral("manageTabs"));
        QVERIFY(tabs != nullptr);
        QCOMPARE(tabs->count(), 5);
        QCOMPARE(tabs->tabText(0), QStringLiteral("配置"));
        QCOMPARE(tabs->tabText(1), QStringLiteral("持久化"));
        QCOMPARE(tabs->tabText(2), QStringLiteral("Token"));
        QCOMPARE(tabs->tabText(3), QStringLiteral("流量"));
        QCOMPARE(tabs->tabText(4), QStringLiteral("系统管理"));
        // P2 interaction/media actions are no longer buried in a workspace
        // tab; they live on the beacon right-click menu (see
        // test_beacon_table's interactionActions* cases).
        QVERIFY(manage.findChild<QWidget*>(QStringLiteral("manageP2Tab")) == nullptr);

        auto* sleepSpin = manage.findChild<QSpinBox*>(QStringLiteral("manageSleepSpin"));
        auto* jitterSpin = manage.findChild<QSpinBox*>(QStringLiteral("manageJitterSpin"));
        QVERIFY(sleepSpin && jitterSpin);
        QCOMPARE(sleepSpin->value(), 15);
        QCOMPARE(jitterSpin->value(), 25);

        // Apply Sleep/Jitter
        sleepSpin->setValue(30);
        jitterSpin->setValue(20);
        auto* applySleepBtn = manage.findChild<QPushButton*>(QStringLiteral("manageApplySleepBtn"));
        QVERIFY(applySleepBtn != nullptr);
        applySleepBtn->click();

        // Keep-Awake
        auto* keepAwakeBtn = manage.findChild<QPushButton*>(QStringLiteral("manageKeepAwakeBtn"));
        QVERIFY(keepAwakeBtn != nullptr);
        keepAwakeBtn->click();

        // Kill Date
        auto* setKillDateBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSetKillDateBtn"));
        QVERIFY(setKillDateBtn != nullptr);
        setKillDateBtn->click();

        // Transport
        auto* migrateTransportBtn = manage.findChild<QPushButton*>(QStringLiteral("manageTransportBtn"));
        QVERIFY(migrateTransportBtn != nullptr);
        migrateTransportBtn->click();

        // Persistence
        auto* persistInstallBtn = manage.findChild<QPushButton*>(QStringLiteral("managePersistInstallBtn"));
        QVERIFY(persistInstallBtn != nullptr);
        persistInstallBtn->click();

        // Token
        auto* tokenTable = manage.findChild<QTableView*>(QStringLiteral("manageTokenTable"));
        QVERIFY(tokenTable && tokenTable->model());
        QCOMPARE(tokenTable->model()->rowCount(), 1);
        auto* makeUserEdit = manage.findChild<QLineEdit*>(QStringLiteral("manageTokenMakeUserEdit"));
        auto* makeBtn = manage.findChild<QPushButton*>(QStringLiteral("manageTokenMakeBtn"));
        auto* revertBtn = manage.findChild<QPushButton*>(QStringLiteral("manageTokenRevertBtn"));
        QVERIFY(makeUserEdit && makeBtn && revertBtn);
        makeUserEdit->setText(QStringLiteral("CORP\\admin"));
        makeBtn->click();
        revertBtn->click();

        // Traffic / Timeline
        auto* trafficTable = manage.findChild<QTableView*>(QStringLiteral("manageTrafficTable"));
        QVERIFY(trafficTable && trafficTable->model());
        QCOMPARE(trafficTable->model()->rowCount(), 1);

        // System administration tab dispatches to the new endpoints.
        auto* svcName = manage.findChild<QLineEdit*>(QStringLiteral("manageSysadminSvcNameEdit"));
        auto* svcBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSysadminSvcBtn"));
        QVERIFY(svcName && svcBtn);
        svcName->setText(QStringLiteral("Spooler"));
        svcBtn->click();

        auto* proxyServer = manage.findChild<QLineEdit*>(QStringLiteral("manageSysadminProxyServerEdit"));
        auto* proxyBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSysadminProxyBtn"));
        QVERIFY(proxyServer && proxyBtn);
        proxyServer->setText(QStringLiteral("127.0.0.1:8080"));
        proxyBtn->click();

        auto* hostsBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSysadminHostsBtn"));
        QVERIFY(hostsBtn != nullptr);
        hostsBtn->click();

        auto* lockBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSysadminLockBtn"));
        QVERIFY(lockBtn != nullptr);
        lockBtn->click();

        auto* regPath = manage.findChild<QLineEdit*>(QStringLiteral("manageSysadminRegPathEdit"));
        auto* regBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSysadminRegBtn"));
        QVERIFY(regPath && regBtn);
        regPath->setText(QStringLiteral("HKLM\\Software"));
        regBtn->click();

        auto* msgEdit = manage.findChild<QPlainTextEdit*>(QStringLiteral("manageSysadminMsgEdit"));
        auto* msgBtn = manage.findChild<QPushButton*>(QStringLiteral("manageSysadminMsgBtn"));
        QVERIFY(msgEdit && msgBtn);
        msgEdit->setPlainText(QStringLiteral("Security notice"));
        msgBtn->click();

        auto hasReq = [&](const QString& method, const QString& pathSuffix) {
            for (const auto& r : api.requests) {
                if (r.method == method && r.path.contains(pathSuffix)) {
                    return true;
                }
            }
            return false;
        };

        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/set_sleep")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/keep_awake")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/kill_date")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/transport")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/persistence")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/token/make")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/token/revert")));
        QVERIFY(hasReq(QStringLiteral("GET"), QStringLiteral("/api/agents/b1/timeline")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/service_manage")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/proxy")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/hosts")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/power")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/reg_list")));
        QVERIFY(hasReq(QStringLiteral("POST"), QStringLiteral("/agents/b1/remote_message")));
    }

    void mainWindowMountsScreenAndManageWorkspaces() {
        zshell::core::AppState state;
        MockRemoteDesktopTransport api;
        const auto b = makeTestBeacon();
        state.setBeacons({b});

        zshell::ui::MainWindow win(&state, &api);

        win.openBeaconWorkspace(QStringLiteral("screen"), b);
        QVERIFY(win.hasWorkspaceWindow(QStringLiteral("screen:b1")));
        auto* screenWindow = win.workspaceWindow(QStringLiteral("screen:b1"));
        QVERIFY(screenWindow != nullptr);
        QVERIFY(screenWindow->isWindow());
        QVERIFY(screenWindow->isVisible());
        QVERIFY(qobject_cast<zshell::ui::RemoteDesktopWorkspace*>(screenWindow->content()) != nullptr);

        win.openBeaconWorkspace(QStringLiteral("manage"), b);
        QVERIFY(win.hasWorkspaceWindow(QStringLiteral("manage:b1")));
        auto* manageWindow = win.workspaceWindow(QStringLiteral("manage:b1"));
        QVERIFY(manageWindow != nullptr);
        QVERIFY(manageWindow->isWindow());
        QVERIFY(manageWindow->isVisible());
        QVERIFY(manageWindow != screenWindow);
        QVERIFY(qobject_cast<zshell::ui::BeaconManageWorkspace*>(manageWindow->content()) != nullptr);
        QCOMPARE(win.workspaceWindowCount(), 2);
    }
};

QTEST_MAIN(RemoteDesktopTest)
#include "test_remote_desktop.moc"
