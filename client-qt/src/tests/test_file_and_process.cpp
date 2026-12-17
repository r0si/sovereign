#include <QtTest/QtTest>

#include <QApplication>
#include <QCoreApplication>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QPushButton>
#include <QSettings>
#include <QSortFilterProxyModel>
#include <QStandardItem>
#include <QStandardItemModel>
#include <QStandardPaths>
#include <QTabWidget>
#include <QTemporaryDir>
#include <QTreeView>
#include <QUrl>
#include <memory>

#include "core/app_state.h"
#include "core/models.h"
#include "models/file_tree_model.h"
#include "net/transport_iface.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"
#include "ui/views/beacon_inspector_drawer.h"
#include "ui/views/sessions_view.h"
#include "ui/workspaces/file_browser_workspace.h"
#include "ui/workspaces/process_tree_workspace.h"

namespace {

struct RecordedRequest {
    QString method;
    QString path;
    QJsonValue jsonBody;
    QByteArray rawBody;
    QString contentType;
};

class MockFileProcessTransport : public sovereign::net::TransportIface {
    Q_OBJECT
public:
    explicit MockFileProcessTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }

    void login(const QString&, const QString&, sovereign::net::ApiCallback) override {}

    void get(const QString& path, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("GET"), path, {}, {}, {}});
        if (nextGetErrorStatus >= 400 && path.contains(QLatin1String("process-tree"))) {
            if (cb) {
                cb(QByteArrayLiteral("{\"success\":false,\"error\":\"snapshot unavailable\"}"),
                   nextGetErrorStatus,
                   QStringLiteral("snapshot unavailable"));
            }
            return;
        }
        if (path.contains(QLatin1String("/transfers/42/file"))) {
            if (cb) {
                cb(downloadPayload, 200, {});
            }
            return;
        }
        if (path.contains(QLatin1String("/process-tree")) && !processTreeResponse.isEmpty()) {
            if (cb) {
                cb(processTreeResponse, 200, {});
            }
            return;
        }
        if (cb) {
            cb(QByteArrayLiteral("{}"), 200, {});
        }
    }

    void postJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST"), path, body, {}, QStringLiteral("application/json")});
        if (path.endsWith(QLatin1String("/transfers"))) {
            transferCommittedOffset = 0;
            const qint64 totalSize = body.toObject().value(QStringLiteral("total_size")).toInteger();
            const QString dir = body.toObject().value(QStringLiteral("direction")).toString();
            const QString remote = body.toObject().value(QStringLiteral("path")).toString();
            const QJsonObject transfer{
                {QStringLiteral("id"), 42},
                {QStringLiteral("direction"), dir},
                {QStringLiteral("remote_path"), remote},
                {QStringLiteral("total_size"), totalSize},
                {QStringLiteral("committed_offset"), 0},
                {QStringLiteral("status"), QStringLiteral("active")},
            };
            const QJsonObject resp{
                {QStringLiteral("success"), true},
                {QStringLiteral("data"), QJsonObject{{QStringLiteral("transfer"), transfer}}},
            };
            if (cb) {
                cb(QJsonDocument(resp).toJson(QJsonDocument::Compact), 200, {});
            }
            return;
        }
        if (path.endsWith(QLatin1String("/transfers/42/resume"))) {
            const QJsonObject transfer{
                {QStringLiteral("id"), 42},
                {QStringLiteral("committed_offset"), downloadPayload.size()},
                {QStringLiteral("status"), QStringLiteral("completed")},
            };
            const QJsonObject resp{
                {QStringLiteral("success"), true},
                {QStringLiteral("data"), QJsonObject{{QStringLiteral("task_id"), 100}, {QStringLiteral("transfer"), transfer}}},
            };
            if (cb) {
                cb(QJsonDocument(resp).toJson(QJsonDocument::Compact), 200, {});
            }
            return;
        }
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
        }
    }

    void putJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("PUT"), path, body, {}, QStringLiteral("application/json")});
        if (path.contains(QLatin1String("/transfers/")) && path.endsWith(QLatin1String("/chunk"))) {
            const QJsonObject obj = body.toObject();
            const QByteArray decoded = QByteArray::fromBase64(
                obj.value(QStringLiteral("data_base64")).toString().toLatin1());
            uploadedChunkSizes.append(decoded.size());
            uploadedBytes.append(decoded);
            transferCommittedOffset += decoded.size();
            const bool isFinal = obj.value(QStringLiteral("final")).toBool();
            const QJsonObject transfer{
                {QStringLiteral("id"), 42},
                {QStringLiteral("committed_offset"), transferCommittedOffset},
                {QStringLiteral("status"), isFinal ? QStringLiteral("completed") : QStringLiteral("active")},
            };
            const QJsonObject resp{
                {QStringLiteral("success"), true},
                {QStringLiteral("data"), QJsonObject{
                    {QStringLiteral("task_id"), 99},
                    {QStringLiteral("transfer"), transfer},
                }},
            };
            if (cb) {
                cb(QJsonDocument(resp).toJson(QJsonDocument::Compact), 200, {});
            }
            return;
        }
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
        }
    }

    void deleteReq(const QString& path, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("DELETE"), path, {}, {}, {}});
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true}"), 200, {});
        }
    }

    void postRaw(const QString& path,
                 const QByteArray& data,
                 const QString& contentType,
                 sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST_RAW"), path, {}, data, contentType});
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true,\"data\":{}}"), 200, {});
        }
    }

    QList<RecordedRequest> requests;
    QByteArray processTreeResponse;
    QByteArray downloadPayload;
    int nextGetErrorStatus = 0;
    qint64 transferCommittedOffset = 0;
    QList<qsizetype> uploadedChunkSizes;
    QByteArray uploadedBytes;

private:
    QUrl m_baseUrl;
};

sovereign::core::Beacon makeBeacon(const QString& id,
                                   const QString& hostname = QStringLiteral("WIN-APP01")) {
    sovereign::core::Beacon b;
    b.id = id;
    b.hostname = hostname;
    b.internalIp = QStringLiteral("10.10.1.5");
    b.username = QStringLiteral("CORP\\svc");
    b.os = QStringLiteral("windows");
    b.arch = QStringLiteral("amd64");
    b.status = QStringLiteral("online");
    return b;
}

int countModelItems(const QAbstractItemModel* model, const QModelIndex& parent = QModelIndex()) {
    int total = 0;
    const int rows = model->rowCount(parent);
    for (int r = 0; r < rows; ++r) {
        ++total;
        total += countModelItems(model, model->index(r, 0, parent));
    }
    return total;
}

QModelIndex findPidIndex(const QAbstractItemModel* model, int targetPid, const QModelIndex& parent = QModelIndex()) {
    const int rows = model->rowCount(parent);
    for (int r = 0; r < rows; ++r) {
        const QModelIndex idx = model->index(r, 0, parent);
        if (idx.data(Qt::DisplayRole).toString().toInt() == targetPid) {
            return idx;
        }
        const QModelIndex childFound = findPidIndex(model, targetPid, idx);
        if (childFound.isValid()) {
            return childFound;
        }
    }
    return {};
}

} // namespace

class FileAndProcessTest : public QObject {
    Q_OBJECT

private:
    std::unique_ptr<QTemporaryDir> m_tempDir;

private slots:
    void initTestCase() {
        QStandardPaths::setTestModeEnabled(true);
        m_tempDir = std::make_unique<QTemporaryDir>(
            QCoreApplication::applicationDirPath() + QStringLiteral("/file-proc-test-XXXXXX"));
        QVERIFY2(m_tempDir->isValid(), qPrintable(m_tempDir->errorString()));
        QSettings::setDefaultFormat(QSettings::IniFormat);
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, m_tempDir->path());
        if (auto* app = qobject_cast<QApplication*>(QCoreApplication::instance())) {
            sovereign::theme::applyLightTheme(*app);
        }
    }

    void cleanupTestCase() {
        m_tempDir.reset();
    }

    void processTreeBuildsParentChildHierarchyAndHandlesOrphans() {
        QList<sovereign::core::ProcessNode> nodes;
        nodes.append({4, 0, QStringLiteral("System"), QStringLiteral("NT AUTHORITY\\SYSTEM"), QStringLiteral("amd64"), {}});
        nodes.append({100, 4, QStringLiteral("services.exe"), QStringLiteral("SYSTEM"), QStringLiteral("amd64"), QStringLiteral("C:\\Windows\\System32\\services.exe")});
        nodes.append({200, 100, QStringLiteral("svchost.exe"), QStringLiteral("LOCAL SERVICE"), QStringLiteral("amd64"), QStringLiteral("C:\\Windows\\System32\\svchost.exe")});
        nodes.append({300, 9999, QStringLiteral("orphan.exe"), QStringLiteral("user"), QStringLiteral("amd64"), {}});
        nodes.append({400, 400, QStringLiteral("selfloop.exe"), QStringLiteral("user"), QStringLiteral("amd64"), {}});
        nodes.append({500, 501, QStringLiteral("cycle_a.exe"), QStringLiteral("user"), QStringLiteral("amd64"), {}});
        nodes.append({501, 500, QStringLiteral("cycle_b.exe"), QStringLiteral("user"), QStringLiteral("amd64"), {}});

        std::unique_ptr<QStandardItemModel> model(
            sovereign::ui::ProcessTreeWorkspace::buildProcessTreeModel(nodes));
        QVERIFY(model != nullptr);
        QCOMPARE(countModelItems(model.get()), 7);

        const QModelIndex idx4 = findPidIndex(model.get(), 4);
        const QModelIndex idx100 = findPidIndex(model.get(), 100);
        const QModelIndex idx200 = findPidIndex(model.get(), 200);
        const QModelIndex idx300 = findPidIndex(model.get(), 300);
        const QModelIndex idx400 = findPidIndex(model.get(), 400);
        const QModelIndex idx500 = findPidIndex(model.get(), 500);
        const QModelIndex idx501 = findPidIndex(model.get(), 501);

        QVERIFY(idx4.isValid());
        QVERIFY(idx100.isValid());
        QVERIFY(idx200.isValid());
        QVERIFY(idx300.isValid());
        QVERIFY(idx400.isValid());
        QVERIFY(idx500.isValid());
        QVERIFY(idx501.isValid());

        QVERIFY(!idx4.parent().isValid());
        QCOMPARE(idx100.parent(), idx4);
        QCOMPARE(idx200.parent(), idx100);
        QVERIFY(!idx300.parent().isValid());
        QVERIFY(!idx400.parent().isValid());
    }

    void fileTreeModelSortsDirectoriesBeforeFiles() {
        sovereign::models::FileTreeModel model;
        QList<sovereign::core::FileEntry> entries;
        entries.append({QStringLiteral("Zebra.bin"), QStringLiteral("C:\\Zebra.bin"), false, 2048, QStringLiteral("2026-01-01"), QStringLiteral("-rw-")});
        entries.append({QStringLiteral("zeta"), QStringLiteral("C:\\zeta"), true, 0, QStringLiteral("2026-01-01"), QStringLiteral("drwx")});
        entries.append({QStringLiteral("alpha.txt"), QStringLiteral("C:\\alpha.txt"), false, 512, QStringLiteral("2026-01-01"), QStringLiteral("-rw-")});
        entries.append({QStringLiteral("Beta"), QStringLiteral("C:\\Beta"), true, 0, QStringLiteral("2026-01-01"), QStringLiteral("drwx")});

        model.setEntries(entries);
        QCOMPARE(model.rowCount(), 4);

        QCOMPARE(model.entryAt(0)->name, QStringLiteral("Beta"));
        QVERIFY(model.entryAt(0)->isDir);
        QCOMPARE(model.entryAt(1)->name, QStringLiteral("zeta"));
        QVERIFY(model.entryAt(1)->isDir);
        QCOMPARE(model.entryAt(2)->name, QStringLiteral("alpha.txt"));
        QVERIFY(!model.entryAt(2)->isDir);
        QCOMPARE(model.entryAt(3)->name, QStringLiteral("Zebra.bin"));
        QVERIFY(!model.entryAt(3)->isDir);

        QCOMPARE(sovereign::models::FileTreeModel::formatByteSize(0), QStringLiteral("0 B"));
        QCOMPARE(sovereign::models::FileTreeModel::formatByteSize(1536), QStringLiteral("1.5 KB"));
        QCOMPARE(sovereign::models::FileTreeModel::formatByteSize(2LL * 1024 * 1024), QStringLiteral("2.0 MB"));
        QCOMPARE(sovereign::models::FileTreeModel::formatByteSize(1024LL * 1024 * 1024), QStringLiteral("1.0 GB"));
    }

    void processTreeWorkspaceFiltersRecursivelyAndSurfacesErrors() {
        sovereign::core::AppState state;
        MockFileProcessTransport transport;
        transport.processTreeResponse = QByteArrayLiteral(
            R"({"success":true,"data":{"processes":"PID\tPPID\tUSER\tNAME\n4\t0\tSYSTEM\tSystem\n100\t4\tSYSTEM\tservices.exe\n200\t100\tSVC\tsvchost.exe\n","source":"process_tree","kind":"process_tree","collected_at":"2026-12-01T10:00:00Z"}})");

        sovereign::ui::ProcessTreeWorkspace procWs(makeBeacon(QStringLiteral("b-proc")), &state, &transport);

        auto* treeView = procWs.findChild<QTreeView*>(QStringLiteral("processTreeView"));
        auto* searchEdit = procWs.findChild<QLineEdit*>(QStringLiteral("processSearchEdit"));
        auto* errorBanner = procWs.findChild<QWidget*>(QStringLiteral("processErrorBanner"));
        QVERIFY(treeView && searchEdit && errorBanner);
        QVERIFY(errorBanner->isHidden());

        // Filtering for grandchild "svchost" must keep ancestor chain (4 -> 100 -> 200) visible.
        searchEdit->setText(QStringLiteral("svchost"));
        const QAbstractItemModel* viewModel = treeView->model();
        QVERIFY(viewModel != nullptr);
        const QModelIndex rootIdx = viewModel->index(0, 0);
        QVERIFY(rootIdx.isValid());
        QCOMPARE(rootIdx.data(Qt::DisplayRole).toString(), QStringLiteral("4"));
        const QModelIndex childIdx = viewModel->index(0, 0, rootIdx);
        QVERIFY(childIdx.isValid());
        QCOMPARE(childIdx.data(Qt::DisplayRole).toString(), QStringLiteral("100"));
        const QModelIndex grandIdx = viewModel->index(0, 0, childIdx);
        QVERIFY(grandIdx.isValid());
        QCOMPARE(grandIdx.data(Qt::DisplayRole).toString(), QStringLiteral("200"));

        // Refresh failure surfaces error banner cleanly.
        transport.nextGetErrorStatus = 404;
        auto* refreshBtn = procWs.findChild<QPushButton*>(QStringLiteral("processRefreshBtn"));
        QVERIFY(refreshBtn != nullptr);
        refreshBtn->click();
        QVERIFY(!errorBanner->isHidden());
    }

    void fileBrowserStreamsChunkedUploadAndMountsInMainWindow() {
        sovereign::core::AppState state;
        MockFileProcessTransport transport;
        const auto beacon = makeBeacon(QStringLiteral("b-file-mw"));
        state.setBeacons({beacon});

        // Create a 600 KB local file (must stream in 256 KB + 256 KB + 88 KB = 3 chunks).
        const QString uploadSrc = m_tempDir->filePath(QStringLiteral("payload.bin"));
        QByteArray expectedBytes(600 * 1024, 'A');
        for (int i = 0; i < expectedBytes.size(); ++i) {
            expectedBytes[i] = static_cast<char>('A' + (i % 26));
        }
        {
            QFile f(uploadSrc);
            QVERIFY(f.open(QIODevice::WriteOnly));
            QCOMPARE(f.write(expectedBytes), expectedBytes.size());
        }

        sovereign::ui::FileBrowserWorkspace fileWs(beacon, &state, &transport);
        fileWs.uploadFileToPath(uploadSrc, QStringLiteral("C:\\Temp\\payload.bin"));

        QTRY_COMPARE_WITH_TIMEOUT(transport.uploadedChunkSizes.size(), 3, 2000);
        QCOMPARE(transport.uploadedChunkSizes.at(0), qsizetype(256 * 1024));
        QCOMPARE(transport.uploadedChunkSizes.at(1), qsizetype(256 * 1024));
        QCOMPARE(transport.uploadedChunkSizes.at(2), qsizetype(88 * 1024));
        QCOMPARE(transport.uploadedBytes, expectedBytes);

        // Verify MainWindow mounts FileBrowserWorkspace and ProcessTreeWorkspace instead of placeholders.
        sovereign::ui::MainWindow win(&state, &transport);
        win.sessionsView()->selectBeaconById(QStringLiteral("b-file-mw"));

        auto* filesBtn = win.beaconInspector()->findChild<QPushButton*>(QStringLiteral("openFilesBtn"));
        auto* procBtn = win.beaconInspector()->findChild<QPushButton*>(QStringLiteral("openProcessBtn"));
        QVERIFY(filesBtn && procBtn);

        filesBtn->click();
        QVERIFY(win.hasWorkspaceTab(QStringLiteral("files:b-file-mw")));
        auto* tabs = win.findChild<QTabWidget*>(QStringLiteral("workspaceTabs"));
        QVERIFY(tabs != nullptr);
        QVERIFY(qobject_cast<sovereign::ui::FileBrowserWorkspace*>(tabs->currentWidget()) != nullptr);

        procBtn->click();
        QVERIFY(win.hasWorkspaceTab(QStringLiteral("process:b-file-mw")));
        QVERIFY(qobject_cast<sovereign::ui::ProcessTreeWorkspace*>(tabs->currentWidget()) != nullptr);

        // Verify chunked pull download writes file cleanly and TSV ls parsing handles dirs/files.
        transport.downloadPayload = QByteArrayLiteral("downloaded-chunk-bytes-0123456789");
        const QString downloadDst = m_tempDir->filePath(QStringLiteral("pulled.bin"));
        fileWs.downloadFileToPath(QStringLiteral("C:\\Temp\\pulled.bin"), downloadDst, transport.downloadPayload.size());
        QTRY_VERIFY_WITH_TIMEOUT(QFile::exists(downloadDst), 2000);
        {
            QFile dl(downloadDst);
            QVERIFY(dl.open(QIODevice::ReadOnly));
            QCOMPARE(dl.readAll(), transport.downloadPayload);
        }

        const auto parsedEntries = sovereign::ui::FileBrowserWorkspace::parseLsText(
            QStringLiteral("Type\tName\tSize\tModified\nFILE\tz.log\t1536\t2026-12-01\nDIR\talpha\t-\t2026-12-01\n"),
            QStringLiteral("C:\\Temp"),
            false);
        QCOMPARE(parsedEntries.size(), 2);
        QCOMPARE(sovereign::ui::FileBrowserWorkspace::parentRemotePath(QStringLiteral("C:\\Temp\\Sub"), false),
                 QStringLiteral("C:\\Temp"));
        QCOMPARE(sovereign::ui::FileBrowserWorkspace::parentRemotePath(QStringLiteral("/var/log"), true),
                 QStringLiteral("/var"));
    }
};

QTEST_MAIN(FileAndProcessTest)
#include "test_file_and_process.moc"
