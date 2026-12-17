#pragma once

#include "core/models.h"

#include <QString>
#include <QWidget>

class QComboBox;
class QDateEdit;
class QFrame;
class QLabel;
class QLineEdit;
class QPlainTextEdit;
class QPoint;
class QPushButton;
class QSpinBox;
class QStandardItemModel;
class QTabWidget;
class QTableView;

namespace sovereign::core {
class AppState;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class BeaconManageWorkspace : public QWidget {
    Q_OBJECT

public:
    explicit BeaconManageWorkspace(const core::Beacon& beacon,
                                   core::AppState* state,
                                   net::TransportIface* api,
                                   QWidget* parent = nullptr);
    ~BeaconManageWorkspace() override = default;

    const core::Beacon& beacon() const { return m_beacon; }

public slots:
    void loadAgentConfig();
    void applySleepJitter();
    void sendKeepAwake(int seconds);
    void setKillDate();
    void clearKillDate();
    void migrateTransport();

    void installPersistence();
    void removePersistence();
    void listPersistence();

    void refreshTokens();
    void listProcessTokens();
    void queryWhoami();
    void revertToken();
    void makeToken();
    void stealToken();
    void impersonateSelectedToken();
    void dropSelectedToken();

    void refreshTimeline();
    void clearErrorBanner();

private slots:
    void onTaskUpdated(const sovereign::core::Task& task);
    void onBeaconUpserted(const sovereign::core::Beacon& beacon);
    void onTokenContextMenuRequested(const QPoint& pos);

private:
    void setupUi();
    QWidget* buildConfigTab(QWidget* parent);
    QWidget* buildPersistenceTab(QWidget* parent);
    QWidget* buildTokenTab(QWidget* parent);
    QWidget* buildTrafficTab(QWidget* parent);

    void showErrorBanner(const QString& message);
    void setStatusNotice(const QString& message);
    void sendPersistenceAction(const QString& action);
    int selectedTokenId() const;
    QString agentPath(const QString& suffix) const;
    void updateHeaderAndTrafficMeta();

    core::Beacon m_beacon;
    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    QLabel* m_headerLabel = nullptr;
    QLabel* m_statusLabel = nullptr;
    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;
    QTabWidget* m_tabs = nullptr;

    // Tab 1: Config
    QSpinBox* m_sleepSpin = nullptr;
    QSpinBox* m_jitterSpin = nullptr;
    QPushButton* m_applySleepBtn = nullptr;
    QSpinBox* m_keepAwakeSpin = nullptr;
    QPushButton* m_keepAwakeBtn = nullptr;
    QPushButton* m_releaseAwakeBtn = nullptr;
    QDateEdit* m_killDateEdit = nullptr;
    QPushButton* m_setKillDateBtn = nullptr;
    QPushButton* m_clearKillDateBtn = nullptr;
    QComboBox* m_transportCombo = nullptr;
    QLineEdit* m_transportUrlEdit = nullptr;
    QPushButton* m_transportBtn = nullptr;

    // Tab 2: Persistence
    QComboBox* m_persistMethodCombo = nullptr;
    QLineEdit* m_persistPathEdit = nullptr;
    QPushButton* m_persistInstallBtn = nullptr;
    QPushButton* m_persistRemoveBtn = nullptr;
    QPushButton* m_persistListBtn = nullptr;
    QPlainTextEdit* m_persistOutput = nullptr;

    // Tab 3: Token
    QPushButton* m_tokenListProcsBtn = nullptr;
    QPushButton* m_tokenWhoamiBtn = nullptr;
    QPushButton* m_tokenRevertBtn = nullptr;
    QPushButton* m_tokenRefreshBtn = nullptr;
    QLineEdit* m_tokenMakeUserEdit = nullptr;
    QLineEdit* m_tokenMakePassEdit = nullptr;
    QComboBox* m_tokenLogonCombo = nullptr;
    QPushButton* m_tokenMakeBtn = nullptr;
    QSpinBox* m_tokenStealPidSpin = nullptr;
    QPushButton* m_tokenStealBtn = nullptr;
    QTableView* m_tokenTable = nullptr;
    QStandardItemModel* m_tokenModel = nullptr;
    QPushButton* m_tokenImpersonateBtn = nullptr;
    QPushButton* m_tokenDropBtn = nullptr;
    QPlainTextEdit* m_tokenOutput = nullptr;

    // Tab 4: Traffic / Timeline
    QLabel* m_totalTasksLabel = nullptr;
    QLabel* m_trafficSleepLabel = nullptr;
    QLabel* m_trafficJitterLabel = nullptr;
    QLabel* m_trafficLastSeenLabel = nullptr;
    QComboBox* m_trafficKindCombo = nullptr;
    QPushButton* m_trafficRefreshBtn = nullptr;
    QTableView* m_trafficTable = nullptr;
    QStandardItemModel* m_trafficModel = nullptr;
};

} // namespace sovereign::ui
