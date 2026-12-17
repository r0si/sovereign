#pragma once

#include "core/models.h"

#include <QWidget>

class QFrame;
class QLabel;
class QPushButton;
class QTableView;
class QTimer;

namespace sovereign::core {
class AppState;
}

namespace sovereign::models {
class BeaconFilterProxyModel;
class BeaconTableModel;
class EventListModel;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class OverviewView : public QWidget {
    Q_OBJECT

public:
    explicit OverviewView(core::AppState* state,
                          net::TransportIface* api,
                          QWidget* parent = nullptr);
    ~OverviewView() override = default;

    int onlineBeaconsCount() const { return m_onlineBeaconsCount; }
    int activeListenersCount() const { return m_activeListenersCount; }
    int pendingTasksCount() const { return m_pendingTasksCount; }
    int eventCount() const { return m_eventCount; }

public slots:
    void refreshDashboard();

signals:
    void beaconActivated(const sovereign::core::Beacon& beacon);
    void openTerminalRequested(const sovereign::core::Beacon& beacon);

private slots:
    void syncFromAppState();
    void onEventAppended(const sovereign::core::EventItem& event);
    void onTaskUpdated(const sovereign::core::Task& task);
    void onBeaconDoubleClicked(const QModelIndex& proxyIndex);

private:
    void setupUi();
    void updateKpiLabels();
    void showErrorBanner(const QString& message);
    void clearErrorBanner();

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    models::BeaconTableModel* m_beaconModel = nullptr;
    models::BeaconFilterProxyModel* m_beaconProxy = nullptr;
    models::EventListModel* m_eventModel = nullptr;

    int m_onlineBeaconsCount = 0;
    int m_activeListenersCount = 0;
    int m_pendingTasksCount = 0;
    int m_eventCount = 0;

    QLabel* m_onlineBeaconsValue = nullptr;
    QLabel* m_activeListenersValue = nullptr;
    QLabel* m_pendingTasksValue = nullptr;
    QLabel* m_todayEventsValue = nullptr;

    QPushButton* m_refreshBtn = nullptr;
    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;

    QTableView* m_beaconsTable = nullptr;
    QTableView* m_eventsTable = nullptr;
    QTimer* m_dashboardDebounceTimer = nullptr;
};

} // namespace sovereign::ui
