#include "models/file_tree_model.h"

#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <algorithm>

namespace sovereign::models {

FileTreeModel::FileTreeModel(QObject* parent)
    : QAbstractTableModel(parent) {}

int FileTreeModel::rowCount(const QModelIndex& parent) const {
    if (parent.isValid()) {
        return 0;
    }
    return static_cast<int>(m_entries.size());
}

int FileTreeModel::columnCount(const QModelIndex& parent) const {
    if (parent.isValid()) {
        return 0;
    }
    return ColCount;
}

QVariant FileTreeModel::data(const QModelIndex& index, int role) const {
    if (!index.isValid() || index.row() < 0 || index.row() >= m_entries.size()) {
        return {};
    }

    const core::FileEntry& entry = m_entries.at(index.row());

    if (role == Qt::DisplayRole) {
        switch (index.column()) {
        case ColName:
            return entry.name;
        case ColSize:
            return entry.isDir ? QStringLiteral("-") : formatByteSize(entry.size);
        case ColModified:
            return entry.modified.isEmpty() ? QStringLiteral("-") : entry.modified;
        case ColPermissions:
            return entry.permissions.isEmpty() ? QStringLiteral("-") : entry.permissions;
        default:
            return {};
        }
    }

    if (role == Qt::DecorationRole && index.column() == ColName && entry.isDir) {
        return theme::svgIcon(QStringLiteral("folder"), theme::Tokens::accent, 16);
    }

    if (role == Qt::FontRole) {
        if (index.column() == ColSize || index.column() == ColModified || index.column() == ColPermissions) {
            return theme::Tokens::monoFont(9.0);
        }
        if (index.column() == ColName) {
            QFont f = theme::Tokens::monoFont(9.5);
            if (entry.isDir) {
                f.setWeight(QFont::DemiBold);
            }
            return f;
        }
    }

    if (role == Qt::TextAlignmentRole && index.column() == ColSize) {
        return QVariant::fromValue(Qt::Alignment(Qt::AlignRight | Qt::AlignVCenter));
    }

    if (role == Qt::ForegroundRole) {
        if (entry.isDir && index.column() == ColName) {
            return theme::Tokens::textPrimary;
        }
        if (index.column() == ColSize || index.column() == ColModified || index.column() == ColPermissions) {
            return theme::Tokens::textSecondary;
        }
    }

    return {};
}

QVariant FileTreeModel::headerData(int section, Qt::Orientation orientation, int role) const {
    if (orientation != Qt::Horizontal || role != Qt::DisplayRole) {
        return {};
    }
    switch (section) {
    case ColName:
        return tr("名称");
    case ColSize:
        return tr("大小");
    case ColModified:
        return tr("修改时间");
    case ColPermissions:
        return tr("权限");
    default:
        return {};
    }
}

void FileTreeModel::setEntries(const QList<core::FileEntry>& entries) {
    beginResetModel();
    m_entries = entries;
    std::sort(m_entries.begin(), m_entries.end(), [](const core::FileEntry& a, const core::FileEntry& b) {
        if (a.isDir != b.isDir) {
            return a.isDir;
        }
        const int cmp = QString::compare(a.name, b.name, Qt::CaseInsensitive);
        if (cmp != 0) {
            return cmp < 0;
        }
        return a.name < b.name;
    });
    endResetModel();
}

QString FileTreeModel::formatByteSize(qint64 bytes) {
    if (bytes <= 0) {
        return QStringLiteral("0 B");
    }
    constexpr double kKb = 1024.0;
    constexpr double kMb = 1024.0 * 1024.0;
    constexpr double kGb = 1024.0 * 1024.0 * 1024.0;

    if (static_cast<double>(bytes) < kKb) {
        return QStringLiteral("%1 B").arg(bytes);
    }
    if (static_cast<double>(bytes) < kMb) {
        return QStringLiteral("%1 KB").arg(static_cast<double>(bytes) / kKb, 0, 'f', 1);
    }
    if (static_cast<double>(bytes) < kGb) {
        return QStringLiteral("%1 MB").arg(static_cast<double>(bytes) / kMb, 0, 'f', 1);
    }
    return QStringLiteral("%1 GB").arg(static_cast<double>(bytes) / kGb, 0, 'f', 1);
}

const core::FileEntry* FileTreeModel::entryAt(int row) const {
    if (row < 0 || row >= m_entries.size()) {
        return nullptr;
    }
    return &m_entries.at(row);
}

} // namespace sovereign::models
