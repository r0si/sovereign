#pragma once

#include "core/models.h"

#include <QAbstractTableModel>
#include <QHash>
#include <QList>
#include <QPointer>
#include <QSet>
#include <QSortFilterProxyModel>
#include <QString>
#include <QTimer>

namespace zshell::models {

class BeaconTableModel : public QAbstractTableModel {
    Q_OBJECT

public:
    enum Column {
        ColStatus = 0,
        ColHostname,
        ColIp,
        ColUser,
        ColOsArch,
        ColProcess,
        ColSleep,
        ColActiveWindow,
        ColLastSeen,
        ColNote,
        ColCount
    };

    static constexpr int PillKindRole = Qt::UserRole + 1;
    static constexpr int BeaconIdRole = Qt::UserRole + 2;
    static constexpr int kCoalesceIntervalMs = 100;

    explicit BeaconTableModel(QObject* parent = nullptr);
    ~BeaconTableModel() override = default;

    int rowCount(const QModelIndex& parent = QModelIndex()) const override;
    int columnCount(const QModelIndex& parent = QModelIndex()) const override;
    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override;
    QVariant headerData(int section, Qt::Orientation orientation, int role = Qt::DisplayRole) const override;

    void setBeacons(const QList<core::Beacon>& beacons);
    void upsertBeacon(const core::Beacon& beacon);
    void removeBeacon(const QString& id);
    void flushPendingUpdates();

    const core::Beacon* beaconAt(int row) const;
    int rowForId(const QString& id) const;

private:
    void rebuildIndex();

    QList<core::Beacon> m_beacons;
    QHash<QString, int> m_rowById;
    QSet<QString> m_dirtyIds;
    QTimer m_flushTimer;
};

class BeaconFilterProxyModel : public QSortFilterProxyModel {
    Q_OBJECT

public:
    explicit BeaconFilterProxyModel(QObject* parent = nullptr);
    ~BeaconFilterProxyModel() override = default;

    void setSourceModel(QAbstractItemModel* sourceModel) override;

    void setSearchText(const QString& text);
    void setStatusFilter(const QString& status);
    void setTagFilter(const QString& tag);

    QString searchText() const { return m_searchText; }
    QString statusFilter() const { return m_statusFilter; }
    QString tagFilter() const { return m_tagFilter; }

protected:
    bool filterAcceptsRow(int sourceRow, const QModelIndex& sourceParent) const override;
    bool lessThan(const QModelIndex& sourceLeft, const QModelIndex& sourceRight) const override;

private:
    QPointer<BeaconTableModel> m_beaconModel;
    QString m_searchText;
    QString m_statusFilter;
    QString m_tagFilter;
};

} // namespace zshell::models
