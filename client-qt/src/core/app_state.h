#pragma once

#include "core/models.h"

#include <QHash>
#include <QJsonObject>
#include <QList>
#include <QObject>
#include <QString>
#include <optional>

namespace sovereign::core {

class AppState : public QObject {
    Q_OBJECT

public:
    static constexpr int kMaxEvents = 2000;

    explicit AppState(QObject* parent = nullptr);
    ~AppState() override = default;

    const QList<Beacon>& beacons() const { return m_beacons; }
    const QList<Listener>& listeners() const { return m_listeners; }
    const QList<EventItem>& events() const { return m_events; }
    std::optional<Beacon> beaconById(const QString& id) const;

    bool wsConnected() const { return m_wsConnected; }
    int wsLatencyMs() const { return m_wsLatencyMs; }
    QString serverUrl() const { return m_serverUrl; }

    void setBeacons(const QList<Beacon>& list);
    void setListeners(const QList<Listener>& list);
    void setConnectionMeta(const QString& serverUrl, bool wsConnected, int latencyMs = -1);
    void resetForServerSwitch();
    void handleWsFrame(const QString& type, const QJsonObject& payload);

signals:
    void beaconsReset();
    void beaconUpserted(sovereign::core::Beacon beacon);
    void beaconRemoved(QString id);
    void newBeaconArrived(sovereign::core::Beacon beacon);
    void taskUpdated(sovereign::core::Task task);
    void beaconOutputChunk(const QString& beaconId,
                           const QString& taskId,
                           const QString& chunk,
                           const QString& streamKind);
    void listenersChanged();
    void eventsReset();
    void eventAppended(sovereign::core::EventItem event);
    void connectionMetaChanged();
    void screenFrameReceived(const QString& beaconId, const QByteArray& imageBytes, const QString& rect);
    void screenStreamError(const QString& beaconId, const QString& errorMessage);

private:
    void rebuildBeaconIndex();
    void upsertBeaconFromJson(const QString& frameType, const QJsonObject& payload);
    void removeBeaconFromJson(const QJsonObject& payload);
    void updateTaskFromJson(const QJsonObject& payload);
    void updateListenersFromJson(const QJsonObject& payload);
    void appendEventFromJson(const QString& frameType, const QJsonObject& payload);

    QList<Beacon> m_beacons;
    QHash<QString, qsizetype> m_beaconIndexById;
    QList<Listener> m_listeners;
    QList<EventItem> m_events;

    QString m_serverUrl;
    bool m_wsConnected = false;
    int m_wsLatencyMs = -1;
};

} // namespace sovereign::core
