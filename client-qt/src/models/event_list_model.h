#pragma once

#include "core/models.h"

#include <QAbstractTableModel>
#include <QList>
#include <QPointer>
#include <QSortFilterProxyModel>
#include <QString>

namespace sovereign::models {

class EventListModel : public QAbstractTableModel {
    Q_OBJECT

public:
    enum Column {
        ColTime = 0,
        ColLevel,
        ColCategory,
        ColBeacon,
        ColMessage,
        ColCount
    };

    static constexpr int PillKindRole = Qt::UserRole + 1;
    static constexpr int EventIdRole = Qt::UserRole + 2;
    static constexpr int kMaxEvents = 2000;

    explicit EventListModel(QObject* parent = nullptr);
    ~EventListModel() override = default;

    int rowCount(const QModelIndex& parent = QModelIndex()) const override;
    int columnCount(const QModelIndex& parent = QModelIndex()) const override;
    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override;
    QVariant headerData(int section, Qt::Orientation orientation, int role = Qt::DisplayRole) const override;

    void setEvents(const QList<core::EventItem>& events);
    void appendEvent(const core::EventItem& event);
    void clear();

    const core::EventItem* eventAt(int row) const;

private:
    QList<core::EventItem> m_events;
};

class EventFilterProxyModel : public QSortFilterProxyModel {
    Q_OBJECT

public:
    explicit EventFilterProxyModel(QObject* parent = nullptr);
    ~EventFilterProxyModel() override = default;

    void setSourceModel(QAbstractItemModel* sourceModel) override;
    void setLevelFilter(const QString& level);
    void setSearchText(const QString& text);

    QString levelFilter() const { return m_levelFilter; }
    QString searchText() const { return m_searchText; }

protected:
    bool filterAcceptsRow(int sourceRow, const QModelIndex& sourceParent) const override;

private:
    QPointer<EventListModel> m_eventModel;
    QString m_levelFilter;
    QString m_searchText;
};

} // namespace sovereign::models
