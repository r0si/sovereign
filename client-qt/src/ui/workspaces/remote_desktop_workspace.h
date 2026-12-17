#pragma once

#include "core/models.h"

#include <QByteArray>
#include <QString>
#include <QWidget>

class QComboBox;
class QFrame;
class QLabel;
class QPushButton;
class QTimer;
class QToolButton;

namespace sovereign::core {
class AppState;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class ScreenCanvasWidget;

class RemoteDesktopWorkspace : public QWidget {
    Q_OBJECT

public:
    explicit RemoteDesktopWorkspace(const core::Beacon& beacon,
                                    core::AppState* state,
                                    net::TransportIface* api,
                                    QWidget* parent = nullptr);
    ~RemoteDesktopWorkspace() override;

    const core::Beacon& beacon() const { return m_beacon; }
    bool isMonitoring() const { return m_monitoring; }
    ScreenCanvasWidget* canvas() const { return m_canvas; }

    bool saveScreenshotToFile(const QString& filePath, QString* errorOut = nullptr) const;

public slots:
    void startMonitoring();
    void stopMonitoring();
    void requestSingleScreenshot();
    void fetchLatestScreenshot();
    void saveScreenshot();
    void clearErrorBanner();

private slots:
    void onInputToggled(bool checked);
    void onRemoteMouseEvent(const QString& action, int x, int y, int button);
    void onRemoteKeyEvent(const QString& action, const QString& key, int modifiers);
    void onScreenFrameReceived(const QString& beaconId, const QByteArray& imageBytes, const QString& rect);
    void onScreenStreamError(const QString& beaconId, const QString& errorMessage);
    void onTaskUpdated(const sovereign::core::Task& task);
    void onCanvasFrameUpdated(const QSize& remoteSize, int decodedCount, int droppedCount);

private:
    void setupUi();
    void showErrorBanner(const QString& message);
    void updateToolbarState();
    void sendRemoteInput(const QJsonObject& payload);
    QString agentPath(const QString& suffix) const;

    core::Beacon m_beacon;
    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    bool m_monitoring = false;
    bool m_pollInFlight = false;
    QString m_lastCaptureId;
    QSize m_lastRemoteSize;
    int m_decodedCount = 0;
    int m_droppedCount = 0;

    QPushButton* m_startBtn = nullptr;
    QPushButton* m_stopBtn = nullptr;
    QPushButton* m_snapshotBtn = nullptr;
    QComboBox* m_intervalCombo = nullptr;
    QComboBox* m_qualityCombo = nullptr;
    QToolButton* m_inputToggleBtn = nullptr;
    QPushButton* m_saveBtn = nullptr;
    QLabel* m_metaLabel = nullptr;

    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;

    ScreenCanvasWidget* m_canvas = nullptr;
    QTimer* m_pollTimer = nullptr;
};

} // namespace sovereign::ui
