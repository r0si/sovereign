#include <QtTest/QtTest>

#include <QApplication>
#include <QBuffer>
#include <QComboBox>
#include <QDateEdit>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QMouseEvent>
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
#include "ui/views/beacon_inspector_drawer.h"
#include "ui/workspaces/beacon_manage_workspace.h"
#include "ui/workspaces/remote_desktop_workspace.h"
#include "ui/workspaces/screen_canvas_widget.h"

namespace {

struct RecordedReq {
    QString method;
    QString path;
    QJsonValue jsonBody;
    QByteArray rawBody;
    QString contentType;
};

class MockRemoteDesktopTransport : public sovereign::net::TransportIface {
    Q_OBJECT
public:
    explicit MockRemoteDesktopTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }
    void login(const QString&, const QString&, sovereign::net::ApiCallback) override {}

    void get(const QString& path, sovereign::net::ApiCallback cb) override {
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
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
    }

    void postJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST"), path, body, {}, QStringLiteral("application/json")});
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true,\"data\":{\"active\":true,\"task_id\":99}}"), 200, {});
        }
    }

    void putJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("PUT"), path, body, {}, QStringLiteral("application/json")});
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
    }

    void deleteReq(const QString& path, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("DELETE"), path, {}, {}, {}});
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
    }

    void postRaw(const QString& path,
                 const QByteArray& data,
                 const QString& contentType,
                 sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST"), path, {}, data, contentType});
        if (cb) cb(QByteArrayLiteral("{\"success\":true,\"data\":{\"task_id\":101}}"), 200, {});
    }

    QList<RecordedReq> requests;
    QByteArray screenshotResponse;
    QByteArray configResponse;
    QByteArray tokensResponse;
    QByteArray timelineResponse;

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

sovereign::core::Beacon makeTestBeacon() {
    sovereign::core::Beacon b;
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
            sovereign::theme::applyLightTheme(*app);
        }
    }

    void cleanupTestCase() {
        m_settingsDir.reset();
    }

    void coordinateMappingHandlesLetterboxing() {
        using sovereign::ui::mapWidgetPointToRemote;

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
        auto* worker = new sovereign::ui::JpegDecodeWorker();
        worker->moveToThread(&workerThread);
        workerThread.start();

        QSignalSpy decodedSpy(worker, &sovereign::ui::JpegDecodeWorker::frameDecoded);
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
        sovereign::ui::ScreenCanvasWidget canvas;
        canvas.resize(640, 480);
        canvas.show();
        QVERIFY(QTest::qWaitForWindowExposed(&canvas));

        QSignalSpy mouseSpy(&canvas, &sovereign::ui::ScreenCanvasWidget::remoteMouseEvent);
        QSignalSpy keySpy(&canvas, &sovereign::ui::ScreenCanvasWidget::remoteKeyEvent);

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
        sovereign::core::AppState state;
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

        sovereign::ui::RemoteDesktopWorkspace ws(makeTestBeacon(), &state, &api);
        ws.resize(900, 620);
        ws.show();
        QVERIFY(QTest::qWaitForWindowExposed(&ws));

        auto* startBtn = ws.findChild<QPushButton*>(QStringLiteral("screenStartBtn"));
        auto* stopBtn = ws.findChild<QPushButton*>(QStringLiteral("screenStopBtn"));
        auto* onceBtn = ws.findChild<QPushButton*>(QStringLiteral("screenSnapshotBtn"));
        auto* inputToggle = ws.findChild<QToolButton*>(QStringLiteral("screenInputToggleBtn"));
        auto* canvas = ws.findChild<sovereign::ui::ScreenCanvasWidget*>(QStringLiteral("screenCanvas"));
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

    void beaconManageWorkspaceCoversFourTabs() {
        sovereign::core::AppState state;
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

        sovereign::ui::BeaconManageWorkspace manage(makeTestBeacon(), &state, &api);
        auto* tabs = manage.findChild<QTabWidget*>(QStringLiteral("manageTabs"));
        QVERIFY(tabs != nullptr);
        QCOMPARE(tabs->count(), 4);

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
    }

    void mainWindowMountsScreenAndManageWorkspaces() {
        sovereign::core::AppState state;
        MockRemoteDesktopTransport api;
        const auto b = makeTestBeacon();
        state.setBeacons({b});

        sovereign::ui::MainWindow win(&state, &api);
        win.beaconInspector()->setBeacon(b);

        emit win.beaconInspector()->openScreenRequested(b.id);
        QVERIFY(win.hasWorkspaceTab(QStringLiteral("screen:b1")));
        QVERIFY(win.findChild<sovereign::ui::RemoteDesktopWorkspace*>() != nullptr);

        emit win.beaconInspector()->openManageRequested(b.id);
        QVERIFY(win.hasWorkspaceTab(QStringLiteral("manage:b1")));
        QVERIFY(win.findChild<sovereign::ui::BeaconManageWorkspace*>() != nullptr);
    }
};

QTEST_MAIN(RemoteDesktopTest)
#include "test_remote_desktop.moc"
