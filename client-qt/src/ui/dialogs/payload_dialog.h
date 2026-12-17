#pragma once

#include <QDialog>
#include <QString>

class QComboBox;
class QFrame;
class QLabel;
class QLineEdit;
class QPlainTextEdit;
class QPushButton;
class QTimer;

namespace sovereign::core {
class AppState;
}

namespace sovereign::net {
class TransportIface;
}

namespace sovereign::ui {

class PayloadDialog : public QDialog {
    Q_OBJECT

public:
    explicit PayloadDialog(core::AppState* state,
                           net::TransportIface* api,
                           QWidget* parent = nullptr);
    ~PayloadDialog() override = default;

    QString targetOs() const;
    QString targetArch() const;
    QString payloadFormat() const;
    QString selectedListenerId() const;
    QString cradleText() const;

public slots:
    void generatePayload();
    void generateOneLiner();
    void copyCradle();
    void downloadCurrentBuild();

signals:
    void buildSubmitted(const QString& buildId);

private:
    void setupUi();
    void populateListeners();
    void pollBuildStatus();
    void showErrorBanner(const QString& message);
    void clearErrorBanner();

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;

    QComboBox* m_osCombo = nullptr;
    QComboBox* m_archCombo = nullptr;
    QComboBox* m_formatCombo = nullptr;
    QComboBox* m_listenerCombo = nullptr;
    QLineEdit* m_profileEdit = nullptr;
    QLineEdit* m_filenameEdit = nullptr;

    QPushButton* m_generateBtn = nullptr;
    QPushButton* m_cradleBtn = nullptr;
    QPushButton* m_downloadBtn = nullptr;
    QPushButton* m_copyCradleBtn = nullptr;

    QLabel* m_buildStatusLabel = nullptr;
    QPlainTextEdit* m_cradleEdit = nullptr;
    QFrame* m_errorBanner = nullptr;
    QLabel* m_errorLabel = nullptr;

    QString m_lastBuildId;
    QTimer* m_pollTimer = nullptr;
};

} // namespace sovereign::ui
