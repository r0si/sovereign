#include "models/event_list_model.h"

#include "ui/theme/pill_delegate.h"
#include "ui/theme/theme_tokens.h"

namespace sovereign::models {
namespace {

QString normalizedLevel(const QString& level) {
    const QString l = level.trimmed().toLower();
    if (l == QLatin1String("err") || l == QLatin1String("error") ||
        l == QLatin1String("critical") || l == QLatin1String("fatal")) {
        return QStringLiteral("error");
    }
    if (l == QLatin1String("warn") || l == QLatin1String("warning")) {
        return QStringLiteral("warn");
    }
    if (l == QLatin1String("info") || l == QLatin1String("ok") || l == QLatin1String("success")) {
        return QStringLiteral("info");
    }
    return l.isEmpty() ? QStringLiteral("info") : l;
}

theme::PillKind eventLevelPillKind(const QString& level) {
    const QString norm = normalizedLevel(level);
    if (norm == QLatin1String("error")) return theme::PillKind::Offline;
    if (norm == QLatin1String("warn")) return theme::PillKind::Sleep;
    if (norm == QLatin1String("info")) return theme::PillKind::Online;
    return theme::PillKind::Neutral;
}

QString eventLevelDisplay(const QString& level) {
    const QString norm = normalizedLevel(level);
    if (norm == QLatin1String("error")) return EventListModel::tr("错误");
    if (norm == QLatin1String("warn")) return EventListModel::tr("警告");
    if (norm == QLatin1String("info")) return EventListModel::tr("信息");
    return norm;
}

} // namespace

EventListModel::EventListModel(QObject* parent)
    : QAbstractTableModel(parent) {}

int EventListModel::rowCount(const QModelIndex& parent) const {
    if (parent.isValid()) return 0;
    return static_cast<int>(m_events.size());
}

int EventListModel::columnCount(const QModelIndex& parent) const {
    if (parent.isValid()) return 0;
    return ColCount;
}

QVariant EventListModel::data(const QModelIndex& index, int role) const {
    if (!index.isValid()) return {};
    const int row = index.row();
    if (row < 0 || row >= m_events.size()) return {};

    const core::EventItem& e = m_events.at(row);

    if (role == EventIdRole) return e.id;
    if (role == PillKindRole) {
        if (index.column() == ColLevel) {
            return QVariant::fromValue(eventLevelPillKind(e.level));
        }
        return {};
    }
    if (role == Qt::FontRole) {
        if (index.column() == ColTime || index.column() == ColBeacon) {
            return theme::Tokens::monoFont(9.0);
        }
        return {};
    }
    if (role == Qt::TextAlignmentRole) {
        if (index.column() == ColLevel) {
            return QVariant::fromValue(Qt::AlignCenter);
        }
        return QVariant::fromValue(static_cast<int>(Qt::AlignVCenter | Qt::AlignLeft));
    }
    if (role == Qt::ToolTipRole && index.column() == ColMessage) {
        return e.message;
    }
    if (role != Qt::DisplayRole) return {};

    switch (index.column()) {
    case ColTime:
        return e.timestamp;
    case ColLevel:
        return eventLevelDisplay(e.level);
    case ColCategory:
        return e.category;
    case ColBeacon:
        return e.beaconId;
    case ColMessage:
        return e.message;
    default:
        return {};
    }
}

QVariant EventListModel::headerData(int section, Qt::Orientation orientation, int role) const {
    if (orientation != Qt::Horizontal || role != Qt::DisplayRole) return {};
    switch (section) {
    case ColTime: return tr("时间");
    case ColLevel: return tr("级别");
    case ColCategory: return tr("分类");
    case ColBeacon: return tr("Beacon");
    case ColMessage: return tr("消息");
    default: return {};
    }
}

void EventListModel::setEvents(const QList<core::EventItem>& events) {
    beginResetModel();
    if (events.size() > kMaxEvents) {
        m_events = events.mid(events.size() - kMaxEvents);
    } else {
        m_events = events;
    }
    endResetModel();
}

void EventListModel::appendEvent(const core::EventItem& event) {
    const int overflow = static_cast<int>(m_events.size()) - kMaxEvents + 1;
    if (overflow > 0) {
        beginRemoveRows(QModelIndex(), 0, overflow - 1);
        m_events.remove(0, overflow);
        endRemoveRows();
    }

    const int row = static_cast<int>(m_events.size());
    beginInsertRows(QModelIndex(), row, row);
    m_events.append(event);
    endInsertRows();
}

void EventListModel::clear() {
    beginResetModel();
    m_events.clear();
    endResetModel();
}

const core::EventItem* EventListModel::eventAt(int row) const {
    if (row < 0 || row >= m_events.size()) return nullptr;
    return &m_events.at(row);
}

EventFilterProxyModel::EventFilterProxyModel(QObject* parent)
    : QSortFilterProxyModel(parent) {
    setDynamicSortFilter(true);
}

void EventFilterProxyModel::setSourceModel(QAbstractItemModel* sourceModel) {
    m_eventModel = qobject_cast<EventListModel*>(sourceModel);
    QSortFilterProxyModel::setSourceModel(sourceModel);
}

void EventFilterProxyModel::setLevelFilter(const QString& level) {
    const QString norm = level.trimmed().isEmpty() ? QString() : normalizedLevel(level);
    if (m_levelFilter == norm) return;
    m_levelFilter = norm;
    invalidateFilter();
}

void EventFilterProxyModel::setSearchText(const QString& text) {
    const QString trimmed = text.trimmed();
    if (m_searchText == trimmed) return;
    m_searchText = trimmed;
    invalidateFilter();
}

bool EventFilterProxyModel::filterAcceptsRow(int sourceRow, const QModelIndex& sourceParent) const {
    Q_UNUSED(sourceParent);
    if (!m_eventModel) return true;
    const core::EventItem* e = m_eventModel->eventAt(sourceRow);
    if (!e) return false;

    if (!m_levelFilter.isEmpty()) {
        if (normalizedLevel(e->level) != m_levelFilter) {
            return false;
        }
    }

    if (!m_searchText.isEmpty()) {
        const bool matched =
            e->category.contains(m_searchText, Qt::CaseInsensitive) ||
            e->beaconId.contains(m_searchText, Qt::CaseInsensitive) ||
            e->message.contains(m_searchText, Qt::CaseInsensitive) ||
            e->level.contains(m_searchText, Qt::CaseInsensitive) ||
            e->timestamp.contains(m_searchText, Qt::CaseInsensitive);
        if (!matched) return false;
    }

    return true;
}

} // namespace sovereign::models
