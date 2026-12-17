#pragma once

#include "core/models.h"

#include <QList>
#include <QPointer>
#include <QString>
#include <QWidget>
#include <memory>

class QComboBox;
class QFile;
class QFrame;
class QLabel;
class QLineEdit;
class QNetworkReply;
class QPoint;
class QProgressBar;
class QPushButton;
class QTimer;
class QToolButton;
class QTreeView;

namespace sovereign::core {
class AppState;
}

namespace sovereign::models {
class FileTreeModel;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class FileBrowserWorkspace : public QWidget {
    Q_OBJECT

public:
    static constexpr qint64 kChunkSize = 256 * 1024;
    static constexpr qint64 kMaxTransferBytes = 50LL * 1024 * 1024;

    explicit FileBrowserWorkspace(const core::Beacon& beacon,
                                  core::AppState* state,
                                  net::TransportIface* api,
                                  QWidget* parent = nullptr);
    ~FileBrowserWorkspace() override;

    const core::Beacon& beacon() const { return m_beacon; }
    QString currentPath() const { return m_currentPath; }

    void navigateTo(const QString& path);
    void navigateUp();
    void refreshDirectory();
    void refreshDrives();

    void uploadFileToPath(const QString& localPath, const QString& remoteDestPath);
    void downloadFileToPath(const QString& remotePath,
                            const QString& localDestPath,
                            qint64 knownSize = 0);

    static QList<core::FileEntry> parseLsText(const QString& text, const QString& baseDir, bool isUnix);
    static QString joinRemotePath(const QString& base, const QString& name, bool isUnix);
    static QString parentRemotePath(const QString& path, bool isUnix);

public slots:
    void cancelActiveTransfer();
    void clearErrorBanner();

private slots:
    void onContextMenuRequested(const QPoint& pos);
    void onEntryDoubleClicked(const QModelIndex& index);
    void onTaskUpdated(const sovereign::core::Task& task);
    void onTransferPollTimeout();

private:
    enum class TransferDirection {
        None = 0,
        Push,
        Pull,
    };

    struct ActiveTransfer {
        bool active = false;
        TransferDirection direction = TransferDirection::None;
        qint64 transferId = 0;
        qint64 totalSize = 0;
        qint64 offset = 0;
        qint64 waitingTaskId = 0;
        bool sentAtLeastOnce = false;
        bool fetchingFile = false;
        QString remotePath;
        QString localPath;
        QString filename;
    };

    void setupUi();
    bool isUnixTarget() const;
    QString defaultRootPath() const;

    void showErrorBanner(const QString& message);
    void showTransferBar(const QString& label, qint64 done, qint64 total);
    void hideTransferBar();

    void sendNextUploadChunk();
    void requestNextPullChunk();
    void fetchCompletedPullFile();
    void pollActiveTransferStatus();
    void completeActiveTransfer(const QString& statusMessage);
    void failActiveTransfer(const QString& errorMessage);

    void handleLsResponse(const QByteArray& body, int httpStatus, const QString& err, const QString& requestedPath);
    void handleDrivesResponse(const QByteArray& body, int httpStatus, const QString& err);
    void applyDrivesText(const QString& text);
    void showFilePreviewDialog(const QString& filePath, const QString& content);

    void readRemoteFile(const core::FileEntry& entry);
    void promptAndUploadToCurrentDir();
    void promptAndDownloadEntry(const core::FileEntry& entry);
    void promptAndMkdir();
    void promptAndRenameEntry(const core::FileEntry& entry);
    void confirmAndDeleteEntry(const core::FileEntry& entry);

    core::Beacon m_beacon;
    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    QString m_currentPath;

    QComboBox* m_driveCombo = nullptr;
    QToolButton* m_drivesRefreshBtn = nullptr;
    QLineEdit* m_pathEdit = nullptr;
    QPushButton* m_goBtn = nullptr;
    QPushButton* m_upBtn = nullptr;
    QPushButton* m_refreshBtn = nullptr;

    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;

    QFrame* m_transferBar = nullptr;
    QLabel* m_transferLabel = nullptr;
    QProgressBar* m_transferProgress = nullptr;
    QPushButton* m_transferCancelBtn = nullptr;

    QTreeView* m_treeView = nullptr;
    models::FileTreeModel* m_model = nullptr;

    qint64 m_pendingLsTaskId = 0;
    QString m_pendingLsPath;
    qint64 m_pendingDrivesTaskId = 0;
    qint64 m_pendingReadTaskId = 0;
    QString m_pendingReadPath;
    qint64 m_pendingOpTaskId = 0;

    ActiveTransfer m_transfer;
    std::unique_ptr<QFile> m_uploadFile;
    std::unique_ptr<QFile> m_downloadFile;
    QPointer<QNetworkReply> m_downloadReply;
    QTimer* m_transferPollTimer = nullptr;
};

} // namespace sovereign::ui
