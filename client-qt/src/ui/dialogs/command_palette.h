#pragma once

#include <QDialog>
#include <QList>
#include <QString>

class QKeyEvent;
class QLabel;
class QLineEdit;
class QListWidget;
class QListWidgetItem;

namespace sovereign::ui {

struct PaletteEntry {
    QString id;
    QString title;
    QString subtitle;
    QString category;
};

class CommandPalette : public QDialog {
    Q_OBJECT

public:
    explicit CommandPalette(QWidget* parent = nullptr);
    ~CommandPalette() override = default;

    void setEntries(const QList<PaletteEntry>& entries);
    QList<PaletteEntry> filterEntries(const QString& query) const;
    void openCentered();

signals:
    void entryActivated(QString id);

protected:
    bool eventFilter(QObject* watched, QEvent* event) override;
    void showEvent(QShowEvent* event) override;

private slots:
    void onQueryChanged(const QString& text);
    void onItemActivated(QListWidgetItem* item);

private:
    void rebuildList(const QString& query);
    void activateCurrentItem();
    void centerOnParentOrScreen();

    QList<PaletteEntry> m_entries;
    QLineEdit* m_searchEdit = nullptr;
    QListWidget* m_listWidget = nullptr;
    QLabel* m_emptyLabel = nullptr;
    bool m_activated = false;
};

} // namespace sovereign::ui
