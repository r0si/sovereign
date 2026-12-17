#pragma once

#include "core/models.h"

#include <QList>
#include <QString>
#include <QWidget>

class QButtonGroup;
class QFrame;
class QItemSelection;
class QLabel;
class QLineEdit;
class QPushButton;
class QStackedWidget;
class QTableView;
class QToolButton;

namespace sovereign::core {
class AppState;
}

namespace sovereign::models {
class BeaconFilterProxyModel;
class BeaconTableModel;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class SessionsView : public QWidget {
    Q_OBJECT

public:
    explicit SessionsView(core::AppState* state,
                          net::TransportIface* api,
                          QWidget* parent = nullptr);
    ~SessionsView() override = default;

    models::BeaconTableModel* tableModel() const { return m_model; }
    models::BeaconFilterProxyModel* proxyModel() const { return m_proxyModel; }
    QTableView* tableView() const { return m_tableView; }

    void setTopologyWidget(QWidget* widget);
    void selectBeaconById(const QString& id);
    QList<core::Beacon> selectedBeacons() const;

public slots:
    void refreshBeacons();

signals:
    void beaconSelected(sovereign::core::Beacon beacon);
    void openWorkspaceRequested(QString kind, sovereign::core::Beacon beacon);

private slots:
    void onSelectionChanged(const QItemSelection& selected, const QItemSelection& deselected);
    void onTableDoubleClicked(const QModelIndex& proxyIndex);
    void onTableContextMenuRequested(const QPoint& pos);

private:
    void setupUi();
    void wireState();
    void showSleepDialog(const QList<core::Beacon>& targets);
    void showNoteDialog(const QList<core::Beacon>& targets);
    void showBatchTaskDialog(const QList<core::Beacon>& targets);
    void showTerminateDialog(const QList<core::Beacon>& targets);
    const core::Beacon* beaconForProxyIndex(const QModelIndex& proxyIndex) const;
    void updateSummaryCount();
    void showErrorBanner(const QString& message);
    void clearErrorBanner();

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    models::BeaconTableModel* m_model = nullptr;
    models::BeaconFilterProxyModel* m_proxyModel = nullptr;

    QButtonGroup* m_viewToggleGroup = nullptr;
    QToolButton* m_listToggleBtn = nullptr;
    QToolButton* m_topoToggleBtn = nullptr;
    QLineEdit* m_searchEdit = nullptr;
    QButtonGroup* m_statusChipGroup = nullptr;
    QPushButton* m_refreshBtn = nullptr;
    QLabel* m_countLabel = nullptr;

    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;

    QStackedWidget* m_stack = nullptr;
    QTableView* m_tableView = nullptr;
    QWidget* m_topologyWidget = nullptr;
};

} // namespace sovereign::ui
