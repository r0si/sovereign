#pragma once

#include "core/models.h"

#include <QAbstractTableModel>
#include <QHash>
#include <QList>
#include <QPointer>
#include <QSortFilterProxyModel>
#include <QString>

namespace sovereign::models {

class TaskTableModel : public QAbstractTableModel {
    Q_OBJECT

public:
    enum Column {
        ColId = 0,
        ColBeacon,
        ColType,
        ColCommand,
        ColStatus,
        ColUpdated,
        ColCount
    };

    static constexpr int PillKindRole = Qt::UserRole + 1;
    static constexpr int TaskIdRole = Qt::UserRole + 2;
    static constexpr int kMaxTasks = 5000;

    explicit TaskTableModel(QObject* parent = nullptr);
    ~TaskTableModel() override = default;

    int rowCount(const QModelIndex& parent = QModelIndex()) const override;
    int columnCount(const QModelIndex& parent = QModelIndex()) const override;
    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override;
    QVariant headerData(int section, Qt::Orientation orientation, int role = Qt::DisplayRole) const override;

    void setTasks(const QList<core::Task>& tasks);
    void upsertTask(const core::Task& task);
    void clear();

    const core::Task* taskAt(int row) const;
    int rowForId(const QString& id) const;

private:
    void rebuildIndex();

    QList<core::Task> m_tasks;
    QHash<QString, int> m_rowById;
};

class TaskFilterProxyModel : public QSortFilterProxyModel {
    Q_OBJECT

public:
    explicit TaskFilterProxyModel(QObject* parent = nullptr);
    ~TaskFilterProxyModel() override = default;

    void setSourceModel(QAbstractItemModel* sourceModel) override;
    void setSearchText(const QString& text);
    void setStatusFilter(const QString& status);

protected:
    bool filterAcceptsRow(int sourceRow, const QModelIndex& sourceParent) const override;

private:
    QPointer<TaskTableModel> m_taskModel;
    QString m_searchText;
    QString m_statusFilter;
};

} // namespace sovereign::models
