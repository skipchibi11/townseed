// Package migrations はデータベースのマイグレーションを実行ファイルに埋め込む。
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
