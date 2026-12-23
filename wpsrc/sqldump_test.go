package wpsrc

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestParseSQLDump(t *testing.T) {
	tests := []struct {
		name    string
		sql     string
		table   string
		columns []string
		rows    [][]sqlValue
	}{
		{
			name:    "mysqldump extended insert without a column list",
			sql:     "INSERT INTO `wp_terms` VALUES (1,'Uncategorized','uncategorized',0),(2,'Go','go',0);\n",
			table:   "wp_terms",
			columns: nil,
			rows: [][]sqlValue{
				{{Text: "1"}, {Text: "Uncategorized"}, {Text: "uncategorized"}, {Text: "0"}},
				{{Text: "2"}, {Text: "Go"}, {Text: "go"}, {Text: "0"}},
			},
		},
		{
			name: "columns from CREATE TABLE",
			sql: "CREATE TABLE IF NOT EXISTS `wp_options` (\n  `option_id` bigint NOT NULL,\n  `option_name` varchar(191),\n  `option_value` longtext,\n  PRIMARY KEY (`option_id`)\n) ENGINE=InnoDB;\n" +
				"INSERT INTO `wp_options` VALUES (1,'home','http://example.test');\n",
			table:   "wp_options",
			columns: []string{"option_id", "option_name", "option_value"},
			rows:    [][]sqlValue{{{Text: "1"}, {Text: "home"}, {Text: "http://example.test"}}},
		},
		{
			name: "CREATE TABLE on one line, and VALUES( with no space",
			sql: "CREATE TABLE `wp_options` (  `option_id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,  `option_name` varchar(64) NOT NULL DEFAULT '',  `option_value` longtext NOT NULL,  PRIMARY KEY (`option_id`),  UNIQUE KEY `option_name` (`option_name`)) ENGINE=MyISAM DEFAULT CHARSET=utf8;\n" +
				"CREATE TABLE `wp_links` (  `link_id` bigint(20)) ENGINE=MyISAM;\n" +
				"INSERT INTO `wp_options` VALUES('1', 'home', 'http://example.test');\n",
			table:   "wp_options",
			columns: []string{"option_id", "option_name", "option_value"},
			rows:    [][]sqlValue{{{Text: "1"}, {Text: "home"}, {Text: "http://example.test"}}},
		},
		{
			name:    "phpMyAdmin column list over several lines",
			sql:     "INSERT INTO `wp_options` (`option_id`, `option_name`) VALUES\n(1, 'home'),\n(2, 'siteurl');\n",
			table:   "wp_options",
			columns: []string{"option_id", "option_name"},
			rows:    [][]sqlValue{{{Text: "1"}, {Text: "home"}}, {{Text: "2"}, {Text: "siteurl"}}},
		},
		{
			name:  "escapes, doubled quotes, NULL, hex and charset introducers",
			sql:   `REPLACE INTO wp_t VALUES ('it\'s a\nline\\ and \"q\"','don''t',NULL,0x414243,_utf8mb4'intro',_binary 0x4142);` + "\n",
			table: "wp_t",
			rows: [][]sqlValue{{
				{Text: "it's a\nline\\ and \"q\""},
				{Text: "don't"},
				{Null: true},
				{Text: "ABC"},
				{Text: "intro"},
				{Text: "AB"},
			}},
		},
		{
			name:  "semicolons and parentheses inside strings",
			sql:   "INSERT INTO `wp_t` VALUES (1,'a; b) (c'),(2,'');\n",
			table: "wp_t",
			rows:  [][]sqlValue{{{Text: "1"}, {Text: "a; b) (c"}}, {{Text: "2"}, {Text: ""}}},
		},
	}
	for _, tt := range tests {
		// Every chunk size from 1 byte up, so values, escapes and statement
		// headers split across reads parse the same as when read whole.
		for chunk := 1; chunk <= len(tt.sql)+1; chunk++ {
			t.Run(fmt.Sprintf("%s/chunk%d", tt.name, chunk), func(t *testing.T) {
				dump, err := parseSQLDumpFrom(sqlDumpArgs{
					Reader: strings.NewReader(tt.sql),
					Chunk:  chunk,
					Want:   func(string) bool { return true },
				})
				if err != nil {
					t.Fatalf("parseSQLDumpFrom() error = %v", err)
				}
				table := dump.tables[tt.table]
				if table == nil {
					t.Fatalf("table %q not parsed; have %v", tt.table, dump.created)
				}
				if tt.columns != nil && !reflect.DeepEqual(table.Columns, tt.columns) {
					t.Errorf("columns = %q, want %q", table.Columns, tt.columns)
				}
				if !reflect.DeepEqual(table.Rows, tt.rows) {
					t.Errorf("rows = %#v\nwant %#v", table.Rows, tt.rows)
				}
			})
		}
	}
}

func TestParseSQLDumpSkipsUnwantedTables(t *testing.T) {
	sql := "INSERT INTO `other` VALUES (1,'x');\nINSERT INTO `wp_posts` VALUES (1,'y');\n"
	dump, err := parseSQLDump([]byte(sql), func(name string) bool { return name == "wp_posts" })
	if err != nil {
		t.Fatalf("parseSQLDump() error = %v", err)
	}
	if dump.tables["other"] != nil {
		t.Errorf("unwanted table was kept")
	}
	if dump.tables["wp_posts"] == nil || len(dump.tables["wp_posts"].Rows) != 1 {
		t.Errorf("wanted table missing or wrong: %#v", dump.tables["wp_posts"])
	}
}
