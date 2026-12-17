#pragma once

#include <QDialog>
#include <QJsonObject>
#include <QString>
#include <QStringList>

class QComboBox;
class QLabel;
class QLineEdit;
class QSpinBox;

namespace sovereign::ui {

class ListenerDialog : public QDialog {
    Q_OBJECT

public:
    explicit ListenerDialog(QWidget* parent = nullptr);
    ~ListenerDialog() override = default;

    void setAvailableProfiles(const QStringList& profiles);

    static bool validateListenerInput(const QString& name,
                                      const QString& host,
                                      int port,
                                      QString* errorOut = nullptr);

    QString listenerName() const;
    QString protocol() const;
    QString host() const;
    int port() const;
    QString profile() const;

    QJsonObject requestPayload() const;

public slots:
    void accept() override;

private:
    void setupUi();

    QLineEdit* m_nameEdit = nullptr;
    QComboBox* m_protocolCombo = nullptr;
    QLineEdit* m_hostEdit = nullptr;
    QSpinBox* m_portSpin = nullptr;
    QComboBox* m_profileCombo = nullptr;
    QLabel* m_errorLabel = nullptr;
};

} // namespace sovereign::ui
