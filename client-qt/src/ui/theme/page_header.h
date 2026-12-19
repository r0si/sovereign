#pragma once

#include <QString>
#include <QWidget>

class QHBoxLayout;
class QLabel;

namespace zshell::ui {

// Shared page heading used by every work-domain view so the console keeps one
// typographic rhythm: small accent overline, strong title, muted subtitle and
// an optional right-aligned action cluster.
class PageHeader : public QWidget {
    Q_OBJECT

public:
    explicit PageHeader(const QString& eyebrow,
                        const QString& title,
                        const QString& subtitle,
                        QWidget* parent = nullptr);

    QHBoxLayout* actionLayout() const { return m_actions; }
    void addAction(QWidget* widget, int stretch = 0, Qt::Alignment alignment = {});
    // Updates the three text slots in place. Views that host several left-nav
    // destinations (listen/payload/profile, credentials/loot/BOF/...) reuse one
    // header and call this whenever the active destination changes.
    void setTexts(const QString& eyebrow, const QString& title, const QString& subtitle);

private:
    QHBoxLayout* m_actions = nullptr;
    QLabel* m_eyebrow = nullptr;
    QLabel* m_title = nullptr;
    QLabel* m_subtitle = nullptr;
};

} // namespace zshell::ui
