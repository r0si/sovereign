#include "net/sse_parser.h"

namespace sovereign::net {

SseParser::SseParser()
    : m_decoder(QStringDecoder::Utf8) {}

QList<SseEvent> SseParser::feed(const QByteArray& chunk) {
    QList<SseEvent> out;
    if (chunk.isEmpty()) {
        return out;
    }

    QString decoded = m_decoder.decode(chunk);
    if (m_atStreamStart && !decoded.isEmpty()) {
        m_atStreamStart = false;
        if (decoded.startsWith(QChar(0xFEFF))) {
            decoded.remove(0, 1);
        }
    }

    m_lineBuffer.append(decoded);
    consumeCompleteLines(out, false);
    return out;
}

QList<SseEvent> SseParser::finish() {
    QList<SseEvent> out;
    if (m_decoder.hasError()) {
        m_decoder.resetState();
    }
    consumeCompleteLines(out, true);
    if (m_hasFields) {
        dispatchEvent(out);
    }
    return out;
}

void SseParser::reset() {
    m_decoder.resetState();
    m_lineBuffer.clear();
    m_eventType.clear();
    m_dataLines.clear();
    m_lastEventId.clear();
    m_hasFields = false;
    m_atStreamStart = true;
}

void SseParser::consumeCompleteLines(QList<SseEvent>& out, bool flushIncomplete) {
    qsizetype lineStart = 0;
    const qsizetype len = m_lineBuffer.size();

    for (qsizetype i = 0; i < len; ++i) {
        const QChar ch = m_lineBuffer.at(i);
        if (ch == QLatin1Char('\n')) {
            processLine(m_lineBuffer.mid(lineStart, i - lineStart), out);
            lineStart = i + 1;
        } else if (ch == QLatin1Char('\r')) {
            if (i + 1 < len) {
                processLine(m_lineBuffer.mid(lineStart, i - lineStart), out);
                if (m_lineBuffer.at(i + 1) == QLatin1Char('\n')) {
                    ++i;
                }
                lineStart = i + 1;
            } else if (flushIncomplete) {
                processLine(m_lineBuffer.mid(lineStart, i - lineStart), out);
                lineStart = i + 1;
            } else {
                // Trailing '\r' might be the first byte of a "\r\n" split across chunks.
                break;
            }
        }
    }

    if (lineStart > 0) {
        m_lineBuffer.remove(0, lineStart);
    }

    if (flushIncomplete && !m_lineBuffer.isEmpty()) {
        processLine(m_lineBuffer, out);
        m_lineBuffer.clear();
    }
}

void SseParser::processLine(const QString& line, QList<SseEvent>& out) {
    if (line.isEmpty()) {
        dispatchEvent(out);
        return;
    }

    if (line.startsWith(QLatin1Char(':'))) {
        return;
    }

    const qsizetype colon = line.indexOf(QLatin1Char(':'));
    QString field;
    QString value;
    if (colon >= 0) {
        field = line.left(colon);
        value = line.mid(colon + 1);
        if (value.startsWith(QLatin1Char(' '))) {
            value.remove(0, 1);
        }
    } else {
        field = line;
    }

    if (field == QLatin1String("event")) {
        m_eventType = value;
        m_hasFields = true;
    } else if (field == QLatin1String("data")) {
        m_dataLines.append(value);
        m_hasFields = true;
    } else if (field == QLatin1String("id")) {
        if (!value.contains(QChar::Null)) {
            m_lastEventId = value;
            m_hasFields = true;
        }
    }
}

void SseParser::dispatchEvent(QList<SseEvent>& out) {
    if (!m_hasFields) {
        return;
    }

    const bool hasPayload = !m_dataLines.isEmpty() || !m_eventType.isEmpty();
    if (hasPayload) {
        SseEvent ev;
        ev.event = m_eventType.isEmpty() ? QStringLiteral("message") : m_eventType;
        ev.data = m_dataLines.join(QLatin1Char('\n'));
        ev.id = m_lastEventId;
        out.append(std::move(ev));
    }

    m_eventType.clear();
    m_dataLines.clear();
    m_hasFields = false;
}

} // namespace sovereign::net
