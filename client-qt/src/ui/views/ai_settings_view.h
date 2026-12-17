#pragma once

#include <QWidget>

class QTabWidget;

namespace sovereign::core {
class AppState;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class AiConsoleView;
class SettingsView;

class AiSettingsView : public QWidget {
    Q_OBJECT

public:
    explicit AiSettingsView(core::AppState* state,
                            net::TransportIface* api,
                            QWidget* parent = nullptr);
    ~AiSettingsView() override = default;

    AiConsoleView* aiConsoleView() const { return m_aiConsoleView; }
    SettingsView* settingsView() const { return m_settingsView; }

public slots:
    void refreshAll();

private:
    QTabWidget* m_tabs = nullptr;
    AiConsoleView* m_aiConsoleView = nullptr;
    SettingsView* m_settingsView = nullptr;
};

} // namespace sovereign::ui
