#pragma once

#include <QDialog>
#include <QJsonObject>
#include <QString>

class QComboBox;
class QLabel;
class QLineEdit;
class QSpinBox;

namespace zshell::ui {

class ListenerDialog : public QDialog {
    Q_OBJECT

public:
    explicit ListenerDialog(QWidget* parent = nullptr);
    ~ListenerDialog() override = default;

    static bool validateListenerInput(const QString& name,
                                      const QString& host,
                                      int port,
                                      QString* errorOut = nullptr);

    QString listenerName() const;
    QString protocol() const;
    QString host() const;
    int port() const;

    QJsonObject requestPayload() const;

public slots:
    void accept() override;

private:
    void setupUi();

    QLineEdit* m_nameEdit = nullptr;
    QComboBox* m_protocolCombo = nullptr;
    QLineEdit* m_hostEdit = nullptr;
    QSpinBox* m_portSpin = nullptr;
    QLabel* m_errorLabel = nullptr;
};

} // namespace zshell::ui
