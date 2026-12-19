#pragma once

#include <QSize>
#include <QString>
#include <QWidget>

class QCloseEvent;
class QLabel;

namespace zshell::ui {

// Optional chrome for an independent workspace window. The defaults produce a
// clean standalone window with only the title in its header.
struct WorkspaceChrome {
    QString subtitle;
    QString iconName;
    QString statusText;
    QString statusTone; // "online" | "sleep" | "offline" | "neutral"
    QSize preferredSize;
};

// A real top-level window that hosts one interactive workspace (terminal,
// files, process tree, remote desktop or beacon management). Workspaces are
// intentionally not docked into the main window: each one gets its own native
// frame, taskbar entry and header so it can be moved to another monitor and
// kept side by side with the console.
class WorkspaceWindow : public QWidget {
    Q_OBJECT

public:
    explicit WorkspaceWindow(const QString& key,
                             const QString& title,
                             QWidget* content,
                             const WorkspaceChrome& chrome = {},
                             QWidget* parent = nullptr);

    QString key() const { return m_key; }
    QWidget* content() const { return m_content; }

signals:
    void closed(const QString& key);

protected:
    void closeEvent(QCloseEvent* event) override;

private:
    QString m_key;
    QWidget* m_content = nullptr;
    QLabel* m_titleLabel = nullptr;
    QLabel* m_subtitleLabel = nullptr;
    QLabel* m_statusPill = nullptr;
};

} // namespace zshell::ui
