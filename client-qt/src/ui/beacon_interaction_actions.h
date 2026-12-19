#pragma once

#include "core/models.h"

#include <QString>
#include <QStringList>
#include <functional>

class QAction;
class QMenu;
class QWidget;

namespace zshell::net {
class TransportIface;
}

namespace zshell::ui {

// Interaction / media / browser-automation actions surfaced directly from the
// beacon right-click menu (sessions table and topology graph). Each entry
// posts the same P2 endpoint the "互动与媒体" workspace tab uses, without
// making the operator open the workspace first.
struct InteractionMenuActions {
    QAction* chatOpen = nullptr;
    QAction* chatSend = nullptr;
    QAction* chatClose = nullptr;
    QAction* recordStart = nullptr;
    QAction* recordStop = nullptr;
    QAction* hiddenDesktopStart = nullptr;
    QAction* hiddenDesktopStop = nullptr;
    QAction* browserStart = nullptr;
    QAction* browserCmd = nullptr;
    QAction* browserStop = nullptr;
};

// CDP methods accepted by the server-side whitelist, in the order shown in the
// pickers (workspace tab and quick-action dialog).
QStringList browserAutomationMethods();

// Appends a labeled "互动与媒体" section to `menu` with the ten feature
// actions directly on the top-level menu (远程交谈 / 屏幕录制 / 隐藏桌面 /
// 浏览器自动化), so the operator can run them straight from the right-click
// menu. Returns the action handles for dispatch.
InteractionMenuActions addInteractionActions(QMenu& menu);

using InteractionNotice = std::function<void(const QString&)>;

// Executes `chosen` when it belongs to `actions`: either dispatches the task
// immediately or prompts for the small amount of input an op needs, then posts
// to /agents/:id/{remote_chat,screen_record,hidden_desktop,browser_automation}.
// Returns true when `chosen` was one of the interaction actions.
bool runInteractionMenuAction(QAction* chosen,
                              const InteractionMenuActions& actions,
                              QWidget* dialogParent,
                              net::TransportIface* api,
                              const core::Beacon& beacon,
                              const InteractionNotice& onSuccess,
                              const InteractionNotice& onError);

} // namespace zshell::ui
