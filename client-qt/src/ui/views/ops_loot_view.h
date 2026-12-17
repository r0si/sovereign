#pragma once

#include <QWidget>

class QCheckBox;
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

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class OpsLootView : public QWidget {
    Q_OBJECT

public:
    explicit OpsLootView(core::AppState* state,
                         net::TransportIface* api,
                         QWidget* parent = nullptr);
    ~OpsLootView() override = default;

public slots:
    void refreshCredentials();
    void refreshLoot();
    void refreshBofs();
    void refreshPivoting();
    void refreshOpsecRules();

private slots:
    void onAddCredentialClicked();
    void onConfirmCredentialClicked();
    void onDeleteCredentialClicked();
    void onToggleSecretVisibility(bool show);
    void onLootBulkDeleteClicked();
    void onRunBofClicked();
    void onDeleteBofClicked();
    void onRunOpsecCheckClicked();

private:
    void setupUi();
    QWidget* createCredentialsTab();
    QWidget* createLootTab();
    QWidget* createBofTab();
    QWidget* createPivotingTab();
    QWidget* createOpsecTab();

    QString selectedRowId(QTableView* table, QStandardItemModel* model) const;
    void showErrorBanner(const QString& message);
    void clearErrorBanner();

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;
    QTabWidget* m_tabs = nullptr;

    // Credentials
    QTableView* m_credsTable = nullptr;
    QStandardItemModel* m_credsModel = nullptr;
    bool m_showSecrets = false;

    // Loot
    QTableView* m_lootTable = nullptr;
    QStandardItemModel* m_lootModel = nullptr;

    // BOF
    QTableView* m_bofTable = nullptr;
    QStandardItemModel* m_bofModel = nullptr;
    QPlainTextEdit* m_bofResultsView = nullptr;

    // Pivoting
    QTableView* m_socksTable = nullptr;
    QStandardItemModel* m_socksModel = nullptr;
    QTableView* m_rportfwdTable = nullptr;
    QStandardItemModel* m_rportfwdModel = nullptr;

    // OPSEC
    QTableView* m_opsecRulesTable = nullptr;
    QStandardItemModel* m_opsecRulesModel = nullptr;
    QLineEdit* m_opsecAgentEdit = nullptr;
    QLineEdit* m_opsecTaskTypeEdit = nullptr;
    QLineEdit* m_opsecUserEdit = nullptr;
    QLineEdit* m_opsecHostEdit = nullptr;
    QCheckBox* m_opsecDaCheck = nullptr;
    QLabel* m_opsecResultLabel = nullptr;
};

} // namespace sovereign::ui
