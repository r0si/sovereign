#pragma once

#include "core/models.h"

#include <QWidget>

class QButtonGroup;
class QComboBox;
class QFrame;
class QLabel;
class QLineEdit;
class QPlainTextEdit;
class QPushButton;
class QStandardItemModel;
class QTabWidget;
class QTableView;

namespace sovereign::core {
class AppState;
}

namespace sovereign::models {
class EventFilterProxyModel;
class EventListModel;
class TaskFilterProxyModel;
class TaskTableModel;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class EventsAuditView : public QWidget {
    Q_OBJECT

public:
    explicit EventsAuditView(core::AppState* state,
                             net::TransportIface* api,
                             QWidget* parent = nullptr);
    ~EventsAuditView() override = default;

    models::TaskTableModel* taskModel() const { return m_taskModel; }
    models::EventListModel* eventModel() const { return m_eventModel; }
    models::EventFilterProxyModel* eventProxyModel() const { return m_eventProxy; }

public slots:
    void refreshTasks();
    void refreshAuditLogs();
    void verifyAuditChain();

private slots:
    void onTaskUpdated(const sovereign::core::Task& task);
    void onEventAppended(const sovereign::core::EventItem& event);
    void onTaskSelectionChanged();

private:
    void setupUi();
    QWidget* createTasksTab();
    QWidget* createEventsTab();
    QWidget* createAuditTab();

    void showErrorBanner(const QString& message);
    void clearErrorBanner();

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;
    QTabWidget* m_tabs = nullptr;

    // Tasks tab
    models::TaskTableModel* m_taskModel = nullptr;
    models::TaskFilterProxyModel* m_taskProxy = nullptr;
    QTableView* m_tasksTable = nullptr;
    QLineEdit* m_taskSearchEdit = nullptr;
    QComboBox* m_taskStatusCombo = nullptr;
    QPlainTextEdit* m_taskOutputEdit = nullptr;

    // Events tab
    models::EventListModel* m_eventModel = nullptr;
    models::EventFilterProxyModel* m_eventProxy = nullptr;
    QTableView* m_eventsTable = nullptr;
    QLineEdit* m_eventSearchEdit = nullptr;
    QButtonGroup* m_levelChipGroup = nullptr;

    // Audit tab
    QTableView* m_auditTable = nullptr;
    QStandardItemModel* m_auditModel = nullptr;
    QLabel* m_auditVerdictLabel = nullptr;

    QString m_selectedTaskId;
};

} // namespace sovereign::ui
