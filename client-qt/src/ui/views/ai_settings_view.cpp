#include "ui/views/ai_settings_view.h"

#include "ui/views/ai_console_view.h"
#include "ui/views/settings_view.h"

#include <QTabWidget>
#include <QVBoxLayout>

namespace sovereign::ui {

AiSettingsView::AiSettingsView(core::AppState* state,
                               net::TransportIface* api,
                               QWidget* parent)
    : QWidget(parent) {
    setProperty("surface", QStringLiteral("canvas"));

    auto* layout = new QVBoxLayout(this);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->setSpacing(0);

    m_tabs = new QTabWidget(this);
    m_tabs->setObjectName(QStringLiteral("aiSettingsTabs"));
    m_tabs->setDocumentMode(true);

    m_aiConsoleView = new AiConsoleView(state, api, m_tabs);
    m_settingsView = new SettingsView(state, api, m_tabs);

    m_tabs->addTab(m_aiConsoleView, tr("AI 控制台"));
    m_tabs->addTab(m_settingsView, tr("系统设置"));

    layout->addWidget(m_tabs, 1);
}

void AiSettingsView::refreshAll() {
    if (m_aiConsoleView) {
        m_aiConsoleView->loadSessions();
    }
    if (m_settingsView) {
        m_settingsView->refreshSettings();
    }
}

} // namespace sovereign::ui
