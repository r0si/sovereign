#pragma once

#include "core/models.h"

#include <QString>
#include <QWidget>

class QLabel;
class QLineEdit;
class QPushButton;
class QSpinBox;

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class BeaconInspectorDrawer : public QWidget {
    Q_OBJECT

public:
    explicit BeaconInspectorDrawer(net::TransportIface* api, QWidget* parent = nullptr);
    ~BeaconInspectorDrawer() override = default;

    QSize sizeHint() const override { return QSize(320, 600); }

    void setBeacon(const core::Beacon& beacon);
    void refreshBeacon(const core::Beacon& beacon);
    void clear();
    const core::Beacon& currentBeacon() const { return m_beacon; }
    bool hasBeacon() const { return !m_beacon.id.isEmpty(); }

signals:
    void openTerminalRequested(const QString& id);
    void openFilesRequested(const QString& id);
    void openProcessRequested(const QString& id);
    void openScreenRequested(const QString& id);
    void openManageRequested(const QString& id);

private slots:
    void onSaveSleepClicked();
    void onSaveNoteClicked();

private:
    void setupUi();
    void refreshFields(bool resetEditors);
    void setFeedback(const QString& text, bool isError = false);

    net::TransportIface* m_api = nullptr;
    core::Beacon m_beacon;
    bool m_sleepDirty = false;
    bool m_noteDirty = false;

    QLabel* m_titleLabel = nullptr;
    QLabel* m_statusPill = nullptr;
    QLabel* m_idValue = nullptr;
    QLabel* m_osArchValue = nullptr;
    QLabel* m_internalIpValue = nullptr;
    QLabel* m_externalIpValue = nullptr;
    QLabel* m_userValue = nullptr;
    QLabel* m_processValue = nullptr;
    QLabel* m_listenerValue = nullptr;
    QLabel* m_parentValue = nullptr;
    QLabel* m_lastSeenValue = nullptr;
    QLabel* m_tagsValue = nullptr;

    QSpinBox* m_sleepSpin = nullptr;
    QSpinBox* m_jitterSpin = nullptr;
    QPushButton* m_saveSleepBtn = nullptr;

    QLineEdit* m_noteEdit = nullptr;
    QPushButton* m_saveNoteBtn = nullptr;
    QLabel* m_feedbackLabel = nullptr;

    QPushButton* m_terminalBtn = nullptr;
    QPushButton* m_filesBtn = nullptr;
    QPushButton* m_processBtn = nullptr;
    QPushButton* m_screenBtn = nullptr;
    QPushButton* m_manageBtn = nullptr;
};

} // namespace sovereign::ui
