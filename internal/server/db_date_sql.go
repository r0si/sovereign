package server

import "gorm.io/gorm"

// SQLite date expressions for aggregate dashboard and stats queries.

// dayAgoHourBucketSelect builds the activity-heatmap projection: an integer
// "days ago" bucket (0 = today, counting up) and the UTC hour of the row.
func dayAgoHourBucketSelect(_ *gorm.DB, col string) string {
	return "CAST((julianday('now') - julianday(" + col + ")) AS INTEGER) as day, " +
		"strftime('%H', " + col + ") as hour, COUNT(*) as count"
}

// dayStringSelectExpr renders a 'YYYY-MM-DD' string bucket for a timestamp column.
func dayStringSelectExpr(_ *gorm.DB, col string) string {
	return "strftime('%Y-%m-%d', " + col + ") as day"
}

// secondsSinceExpr renders "ref - col" as an integer count of seconds.
func secondsSinceExpr(_ *gorm.DB, refSQL, col string) string {
	return "CAST(strftime('%s', " + refSQL + ") - strftime('%s', " + col + ") AS INTEGER)"
}
