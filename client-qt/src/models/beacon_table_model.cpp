#include "models/beacon_table_model.h"

#include "ui/theme/pill_delegate.h"

#include <QDateTime>
#include <algorithm>

namespace zshell::models {
namespace {

theme::PillKind statusPillKind(const QString& status) {
    if (status.compare(QStringLiteral("online"), Qt::CaseInsensitive) == 0) {
        return theme::PillKind::Online;
    }
    if (status.compare(QStringLiteral("sleep"), Qt::CaseInsensitive) == 0) {
        return theme::PillKind::Sleep;
    }
    return theme::PillKind::Offline;
}

int statusRank(const QString& status) {
    if (status.compare(QStringLiteral("online"), Qt::CaseInsensitive) == 0) {
        return 0;
    }
    if (status.compare(QStringLiteral("sleep"), Qt::CaseInsensitive) == 0) {
        return 1;
    }
    return 2;
}

theme::PillKind integrityPillKind(const QString& integrity) {
    if (integrity.compare(QStringLiteral("system"), Qt::CaseInsensitive) == 0 ||
        integrity.compare(QStringLiteral("high"), Qt::CaseInsensitive) == 0 ||
        integrity.compare(QStringLiteral("root"), Qt::CaseInsensitive) == 0) {
        return theme::PillKind::Elevated;
    }
    return theme::PillKind::Neutral;
}

QString formatIp(const core::Beacon& b) {
    if (!b.internalIp.isEmpty() && !b.externalIp.isEmpty() && b.internalIp != b.externalIp) {
        return QStringLiteral("%1 / %2").arg(b.internalIp, b.externalIp);
    }
    if (!b.internalIp.isEmpty()) {
        return b.internalIp;
    }
    return b.externalIp;
}

QString formatOsArch(const core::Beacon& b) {
    if (!b.os.isEmpty() && !b.arch.isEmpty()) {
        return QStringLiteral("%1 / %2").arg(b.os, b.arch);
    }
    return !b.os.isEmpty() ? b.os : b.arch;
}

QString formatProcess(const core::Beacon& b) {
    if (!b.processName.isEmpty() && b.pid > 0) {
        return QStringLiteral("%1 (%2)").arg(b.processName).arg(b.pid);
    }
    if (!b.processName.isEmpty()) {
        return b.processName;
    }
    return b.pid > 0 ? QString::number(b.pid) : QString();
}

QString formatLastSeen(const QString& raw) {
    if (raw.isEmpty()) {
        return {};
    }
    const QDateTime parsed = QDateTime::fromString(raw, Qt::ISODateWithMs);
    if (!parsed.isValid()) {
        return raw;
    }
    return parsed.toLocalTime().toString(QStringLiteral("yyyy-MM-dd HH:mm:ss"));
}

} // namespace

BeaconTableModel::BeaconTableModel(QObject* parent)
    : QAbstractTableModel(parent) {
    m_flushTimer.setSingleShot(true);
    m_flushTimer.setInterval(kCoalesceIntervalMs);
    connect(&m_flushTimer, &QTimer::timeout, this, &BeaconTableModel::flushPendingUpdates);
}

int BeaconTableModel::rowCount(const QModelIndex& parent) const {
    if (parent.isValid()) {
        return 0;
    }
    return static_cast<int>(m_beacons.size());
}

int BeaconTableModel::columnCount(const QModelIndex& parent) const {
    if (parent.isValid()) {
        return 0;
    }
    return ColCount;
}

QVariant BeaconTableModel::data(const QModelIndex& index, int role) const {
    if (!index.isValid()) {
        return {};
    }
    const int row = index.row();
    if (row < 0 || row >= m_beacons.size()) {
        return {};
    }
    const core::Beacon& b = m_beacons.at(row);

    if (role == BeaconIdRole) {
        return b.id;
    }

    if (role == PillKindRole) {
        if (index.column() == ColStatus) {
            return QVariant::fromValue(statusPillKind(b.status));
        }
        if (index.column() == ColUser) {
            return QVariant::fromValue(integrityPillKind(b.integrity));
        }
        return {};
    }

    if (role == Qt::TextAlignmentRole) {
        if (index.column() == ColStatus || index.column() == ColUser) {
            return QVariant::fromValue(Qt::AlignCenter);
        }
        return QVariant::fromValue(static_cast<int>(Qt::AlignVCenter | Qt::AlignLeft));
    }

    if (role == Qt::ToolTipRole) {
        if (index.column() == ColHostname) {
            return QStringLiteral("%1 (%2)").arg(b.hostname.isEmpty() ? b.id : b.hostname, b.id);
        }
        if (index.column() == ColIp) {
            return formatIp(b);
        }
        if (index.column() == ColProcess) {
            return formatProcess(b);
        }
        if (index.column() == ColLastSeen) {
            return b.lastSeen;
        }
        if (index.column() == ColActiveWindow && !b.activeWindow.isEmpty()) {
            return b.activeWindow;
        }
        if (index.column() == ColNote && !b.tags.isEmpty()) {
            const QString tagsText = b.tags.join(QStringLiteral(", "));
            return b.note.isEmpty() ? tagsText : QStringLiteral("%1\n[%2]").arg(b.note, tagsText);
        }
        return {};
    }

    if (role != Qt::DisplayRole) {
        return {};
    }

    switch (index.column()) {
    case ColStatus:
        switch (statusPillKind(b.status)) {
        case theme::PillKind::Online:
            return tr("在线");
        case theme::PillKind::Sleep:
            return tr("休眠");
        case theme::PillKind::Offline:
        default:
            return tr("离线");
        }
    case ColHostname:
        return b.hostname.isEmpty() ? b.id : b.hostname;
    case ColIp:
        return formatIp(b);
    case ColUser:
        return b.username;
    case ColOsArch:
        return formatOsArch(b);
    case ColProcess:
        return formatProcess(b);
    case ColSleep:
        return QStringLiteral("%1s / %2%").arg(b.sleepSec).arg(b.jitterPct);
    case ColActiveWindow:
        return b.activeWindow.isEmpty() ? QStringLiteral("-") : b.activeWindow;
    case ColLastSeen:
        return formatLastSeen(b.lastSeen);
    case ColNote:
        return b.note;
    default:
        return {};
    }
}

QVariant BeaconTableModel::headerData(int section, Qt::Orientation orientation, int role) const {
    if (orientation != Qt::Horizontal || role != Qt::DisplayRole) {
        return {};
    }
    switch (section) {
    case ColStatus:
        return tr("状态");
    case ColHostname:
        return tr("主机名");
    case ColIp:
        return tr("IP 地址");
    case ColUser:
        return tr("用户");
    case ColOsArch:
        return tr("系统 / 架构");
    case ColProcess:
        return tr("进程");
    case ColSleep:
        return tr("Sleep / Jitter");
    case ColActiveWindow:
        return tr("当前窗口");
    case ColLastSeen:
        return tr("最近回连");
    case ColNote:
        return tr("备注");
    default:
        return {};
    }
}

void BeaconTableModel::setBeacons(const QList<core::Beacon>& beacons) {
    m_flushTimer.stop();
    m_dirtyIds.clear();

    beginResetModel();
    m_beacons = beacons;
    rebuildIndex();
    endResetModel();
}

void BeaconTableModel::upsertBeacon(const core::Beacon& beacon) {
    if (beacon.id.isEmpty()) {
        return;
    }

    const auto it = m_rowById.constFind(beacon.id);
    if (it == m_rowById.cend()) {
        const int row = static_cast<int>(m_beacons.size());
        beginInsertRows(QModelIndex(), row, row);
        m_beacons.append(beacon);
        m_rowById.insert(beacon.id, row);
        endInsertRows();
        return;
    }

    const int row = it.value();
    if (row < 0 || row >= m_beacons.size()) {
        return;
    }
    if (m_beacons.at(row) == beacon) {
        return;
    }

    m_beacons[row] = beacon;
    m_dirtyIds.insert(beacon.id);
    if (!m_flushTimer.isActive()) {
        m_flushTimer.start();
    }
}

void BeaconTableModel::removeBeacon(const QString& id) {
    if (id.isEmpty()) {
        return;
    }
    m_dirtyIds.remove(id);

    const auto it = m_rowById.constFind(id);
    if (it == m_rowById.cend()) {
        return;
    }
    const int row = it.value();
    if (row < 0 || row >= m_beacons.size()) {
        return;
    }

    beginRemoveRows(QModelIndex(), row, row);
    m_beacons.removeAt(row);
    m_rowById.remove(id);
    for (int i = row; i < m_beacons.size(); ++i) {
        if (!m_beacons.at(i).id.isEmpty()) {
            m_rowById.insert(m_beacons.at(i).id, i);
        }
    }
    endRemoveRows();
}

void BeaconTableModel::flushPendingUpdates() {
    m_flushTimer.stop();
    if (m_dirtyIds.isEmpty()) {
        return;
    }

    QList<int> dirtyRows;
    dirtyRows.reserve(m_dirtyIds.size());
    for (const QString& id : std::as_const(m_dirtyIds)) {
        const int row = rowForId(id);
        if (row >= 0) {
            dirtyRows.append(row);
        }
    }
    m_dirtyIds.clear();

    if (dirtyRows.isEmpty()) {
        return;
    }

    std::sort(dirtyRows.begin(), dirtyRows.end());
    int spanStart = dirtyRows.first();
    int spanEnd = spanStart;

    for (qsizetype i = 1; i < dirtyRows.size(); ++i) {
        const int r = dirtyRows.at(i);
        if (r == spanEnd + 1) {
            spanEnd = r;
        } else if (r > spanEnd + 1) {
            emit dataChanged(index(spanStart, 0), index(spanEnd, ColCount - 1));
            spanStart = r;
            spanEnd = r;
        }
    }
    emit dataChanged(index(spanStart, 0), index(spanEnd, ColCount - 1));
}

const core::Beacon* BeaconTableModel::beaconAt(int row) const {
    if (row < 0 || row >= m_beacons.size()) {
        return nullptr;
    }
    return &m_beacons.at(row);
}

int BeaconTableModel::rowForId(const QString& id) const {
    return m_rowById.value(id, -1);
}

void BeaconTableModel::rebuildIndex() {
    m_rowById.clear();
    m_rowById.reserve(m_beacons.size());
    for (int i = 0; i < m_beacons.size(); ++i) {
        if (!m_beacons.at(i).id.isEmpty()) {
            m_rowById.insert(m_beacons.at(i).id, i);
        }
    }
}

BeaconFilterProxyModel::BeaconFilterProxyModel(QObject* parent)
    : QSortFilterProxyModel(parent) {
    setDynamicSortFilter(true);
    setSortCaseSensitivity(Qt::CaseInsensitive);
}

void BeaconFilterProxyModel::setSourceModel(QAbstractItemModel* sourceModel) {
    m_beaconModel = qobject_cast<BeaconTableModel*>(sourceModel);
    QSortFilterProxyModel::setSourceModel(sourceModel);
}

void BeaconFilterProxyModel::setSearchText(const QString& text) {
    const QString trimmed = text.trimmed();
    if (m_searchText == trimmed) {
        return;
    }
    m_searchText = trimmed;
    invalidateFilter();
}

void BeaconFilterProxyModel::setStatusFilter(const QString& status) {
    const QString trimmed = status.trimmed();
    if (m_statusFilter == trimmed) {
        return;
    }
    m_statusFilter = trimmed;
    invalidateFilter();
}

void BeaconFilterProxyModel::setTagFilter(const QString& tag) {
    const QString trimmed = tag.trimmed();
    if (m_tagFilter == trimmed) {
        return;
    }
    m_tagFilter = trimmed;
    invalidateFilter();
}

bool BeaconFilterProxyModel::filterAcceptsRow(int sourceRow, const QModelIndex& sourceParent) const {
    Q_UNUSED(sourceParent);
    if (!m_beaconModel) {
        return true;
    }
    const core::Beacon* b = m_beaconModel->beaconAt(sourceRow);
    if (!b) {
        return false;
    }

    if (!m_statusFilter.isEmpty()) {
        if (b->status.compare(m_statusFilter, Qt::CaseInsensitive) != 0) {
            return false;
        }
    }

    if (!m_tagFilter.isEmpty()) {
        bool hasTag = false;
        for (const QString& tag : b->tags) {
            if (tag.compare(m_tagFilter, Qt::CaseInsensitive) == 0) {
                hasTag = true;
                break;
            }
        }
        if (!hasTag) {
            return false;
        }
    }

    if (!m_searchText.isEmpty()) {
        const bool matched =
            b->hostname.contains(m_searchText, Qt::CaseInsensitive) ||
            b->internalIp.contains(m_searchText, Qt::CaseInsensitive) ||
            b->externalIp.contains(m_searchText, Qt::CaseInsensitive) ||
            b->username.contains(m_searchText, Qt::CaseInsensitive) ||
            b->activeWindow.contains(m_searchText, Qt::CaseInsensitive) ||
            b->note.contains(m_searchText, Qt::CaseInsensitive) ||
            std::any_of(b->tags.cbegin(), b->tags.cend(), [this](const QString& tag) {
                return tag.contains(m_searchText, Qt::CaseInsensitive);
            });
        if (!matched) {
            return false;
        }
    }

    return true;
}

bool BeaconFilterProxyModel::lessThan(const QModelIndex& sourceLeft, const QModelIndex& sourceRight) const {
    if (m_beaconModel) {
        const core::Beacon* left = m_beaconModel->beaconAt(sourceLeft.row());
        const core::Beacon* right = m_beaconModel->beaconAt(sourceRight.row());
        if (left && right) {
            switch (sourceLeft.column()) {
            case BeaconTableModel::ColStatus: {
                const int lr = statusRank(left->status);
                const int rr = statusRank(right->status);
                if (lr != rr) {
                    return lr < rr;
                }
                break;
            }
            case BeaconTableModel::ColSleep:
                if (left->sleepSec != right->sleepSec) {
                    return left->sleepSec < right->sleepSec;
                }
                return left->jitterPct < right->jitterPct;
            default:
                break;
            }
        }
    }
    return QSortFilterProxyModel::lessThan(sourceLeft, sourceRight);
}

} // namespace zshell::models
