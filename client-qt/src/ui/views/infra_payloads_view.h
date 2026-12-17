#pragma once

#include "core/models.h"

#include <QJsonArray>
#include <QWidget>

class QFrame;
class QLabel;
class QListWidget;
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

class InfraPayloadsView : public QWidget {
    Q_OBJECT

public:
    explicit InfraPayloadsView(core::AppState* state,
                               net::TransportIface* api,
                               QWidget* parent = nullptr);
    ~InfraPayloadsView() override = default;

public slots:
    void refreshListeners();
    void refreshBuilds();
    void refreshProfiles();

private slots:
    void syncListenersFromState();
    void onCreateListenerClicked();
    void onStartListenerClicked();
    void onStopListenerClicked();
    void onDeleteListenerClicked();
    void onGeneratePayloadClicked();
    void onDownloadBuildClicked();
    void onProfileSelectionChanged();
    void onValidateProfileClicked();
    void onSaveProfileClicked();
    void onDeleteProfileClicked();

private:
    void setupUi();
    QWidget* createListenersTab();
    QWidget* createPayloadsTab();
    QWidget* createProfilesTab();

    QString selectedListenerId() const;
    QString selectedBuildId() const;
    void showErrorBanner(const QString& message);
    void clearErrorBanner();

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;
    QTabWidget* m_tabs = nullptr;

    // Listeners tab
    QTableView* m_listenersTable = nullptr;
    QStandardItemModel* m_listenersModel = nullptr;

    // Payloads tab
    QTableView* m_buildsTable = nullptr;
    QStandardItemModel* m_buildsModel = nullptr;

    // Profiles tab
    QListWidget* m_profilesList = nullptr;
    QPlainTextEdit* m_profileEditor = nullptr;
    QLabel* m_profileStatusLabel = nullptr;
    QJsonArray m_profilesData;
};

} // namespace sovereign::ui
