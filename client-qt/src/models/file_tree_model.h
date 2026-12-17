#pragma once

#include "core/models.h"

#include <QAbstractTableModel>
#include <QList>
#include <QString>

namespace sovereign::models {

class FileTreeModel : public QAbstractTableModel {
    Q_OBJECT

public:
    enum Column {
        ColName = 0,
        ColSize,
        ColModified,
        ColPermissions,
        ColCount
    };

    explicit FileTreeModel(QObject* parent = nullptr);
    ~FileTreeModel() override = default;

    int rowCount(const QModelIndex& parent = QModelIndex()) const override;
    int columnCount(const QModelIndex& parent = QModelIndex()) const override;
    QVariant data(const QModelIndex& index, int role = Qt::DisplayRole) const override;
    QVariant headerData(int section, Qt::Orientation orientation, int role = Qt::DisplayRole) const override;

    void setEntries(const QList<core::FileEntry>& entries);
    static QString formatByteSize(qint64 bytes);
    const core::FileEntry* entryAt(int row) const;

private:
    QList<core::FileEntry> m_entries;
};

} // namespace sovereign::models
