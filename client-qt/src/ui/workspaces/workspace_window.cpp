#include "ui/workspaces/workspace_window.h"

#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <QCloseEvent>
#include <QFrame>
#include <QHBoxLayout>
#include <QLabel>
#include <QVBoxLayout>

namespace zshell::ui {

WorkspaceWindow::WorkspaceWindow(const QString& key,
                                 const QString& title,
                                 QWidget* content,
                                 const WorkspaceChrome& chrome,
                                 QWidget* parent)
    : QWidget(parent, Qt::Window),
      m_key(key),
      m_content(content) {
    setObjectName(QStringLiteral("workspaceWindow"));
    setProperty("surface", QStringLiteral("canvas"));
    setAttribute(Qt::WA_DeleteOnClose, true);
    setWindowTitle(QStringLiteral("%1 — Zshell Console").arg(title));
    setWindowIcon(theme::svgIcon(QStringLiteral("overview"), theme::Tokens::accent, 24));
    setMinimumSize(760, 520);
    resize(chrome.preferredSize.isValid() ? chrome.preferredSize : QSize(1180, 760));

    auto* root = new QVBoxLayout(this);
    root->setContentsMargins(0, 0, 0, 0);
    root->setSpacing(0);

    auto* header = new QFrame(this);
    header->setObjectName(QStringLiteral("workspaceHeader"));
    auto* headerLayout = new QHBoxLayout(header);
    headerLayout->setContentsMargins(18, 12, 18, 12);
    headerLayout->setSpacing(12);

    auto* iconTile = new QLabel(header);
    iconTile->setObjectName(QStringLiteral("workspaceIconTile"));
    iconTile->setFixedSize(40, 40);
    iconTile->setAlignment(Qt::AlignCenter);
    const QString iconName = chrome.iconName.isEmpty() ? QStringLiteral("terminal") : chrome.iconName;
    iconTile->setPixmap(theme::svgIcon(iconName, theme::Tokens::accent, 20).pixmap(20, 20));
    headerLayout->addWidget(iconTile, 0, Qt::AlignVCenter);

    auto* titleCol = new QVBoxLayout();
    titleCol->setContentsMargins(0, 0, 0, 0);
    titleCol->setSpacing(1);

    m_titleLabel = new QLabel(title, header);
    m_titleLabel->setObjectName(QStringLiteral("workspaceTitleLabel"));
    titleCol->addWidget(m_titleLabel);

    m_subtitleLabel = new QLabel(chrome.subtitle, header);
    m_subtitleLabel->setObjectName(QStringLiteral("workspaceSubtitleLabel"));
    m_subtitleLabel->setProperty("role", QStringLiteral("muted"));
    m_subtitleLabel->setVisible(!chrome.subtitle.isEmpty());
    titleCol->addWidget(m_subtitleLabel);

    headerLayout->addLayout(titleCol, 1);

    m_statusPill = new QLabel(chrome.statusText, header);
    m_statusPill->setObjectName(QStringLiteral("workspaceStatusPill"));
    m_statusPill->setProperty("role", QStringLiteral("workspacePill"));
    m_statusPill->setProperty("tone", chrome.statusTone.isEmpty() ? QStringLiteral("neutral") : chrome.statusTone);
    m_statusPill->setAlignment(Qt::AlignCenter);
    m_statusPill->setVisible(!chrome.statusText.isEmpty());
    headerLayout->addWidget(m_statusPill, 0, Qt::AlignVCenter);

    root->addWidget(header);

    if (content) {
        content->setParent(this);
        root->addWidget(content, 1);
    }
}

void WorkspaceWindow::closeEvent(QCloseEvent* event) {
    emit closed(m_key);
    QWidget::closeEvent(event);
}

} // namespace zshell::ui
