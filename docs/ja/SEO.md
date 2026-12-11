[English](../en/SEO.md) | [Русский](../ru/SEO.md) | [Français](../fr/SEO.md) | [Español](../es/SEO.md) | [Deutsch](../de/SEO.md) | [Українська](../uk/SEO.md) | [日本語](../ja/SEO.md)

# SEO と多言語ガイド

SimpleCMS はテクニカル SEO、構造化データ、多言語ルーティング、OpenGraph 画像自動生成、リダイレクト管理、検索監査ツールを標準搭載しています。

## 1. メタデータ・OpenGraph・JSON-LD

すべての公開ページは `internal/seo` によって統一された `<head>` を出力します：

- **Canonical と Robots：** `SIMPLECMS_BASE_URL` 基準の絶対正規 URL を生成し、下書き・検索結果・2 ページ目以降・`/setup`・管理画面・API には自動で `noindex` を付与します。
- **OpenGraph と Twitter Cards：** `og:type`、`og:title`、`og:description`、`og:url`、`og:image`（`1200x630`）、`og:locale`、`og:locale:alternate`、`article:published_time`、`article:modified_time`、`article:tag`、`twitter:card`。
- **JSON-LD（`json.Marshal`）：** `WebSite`（`SearchAction` 付き）、`Person`、`BlogPosting`、表示と一致する `BreadcrumbList`、プロジェクト向け `SoftwareSourceCode` / `CreativeWork` を `</script>` エスケープ付きで出力します。
- **優先順位：** 明示的な `seo_title` / `seo_description` -> 記事タイトル / `excerpt`（約 155 文字のプレーンテキスト） -> グローバル SEO 既定値。

## 2. 多言語ルーティングと hreflang

公開ページは **7 言語**（`en`、`ru`、`fr`、`es`、`de`、`uk`、`ja`）に対応します：

- サイトの既定言語はルートパス（`/...`）、その他の言語は `/{lang}/...`（例：`/ja/datalogs/...`、`/de/...`）で配信されます。
- 各 HTML は正しい `<html lang="...">`、利用可能な翻訳ごとの `<link rel="alternate" hreflang="...">`、および `x-default` を出力します。
- `/` へのボットアクセスには `Accept-Language` リダイレクトを行わず既定言語を返し、クローラーループを防ぎます。
- 関連翻訳（`translation_group`）は実際に公開されている翻訳記事のみへ切り替わり、リンク切れや 404 を起こしません。

## 3. Sitemap・Robots・フィード・IndexNow

- **`/sitemap.xml`：** 5,000 URL 超で自動的にサイトマップインデックスへ分割（50,000 URL / 50 MB 上限準拠）、実更新日時 `updated_at` による `lastmod`、`<image:image>`、`<xhtml:link rel="alternate">` を出力し、下書きと `noindex` を除外します。
- **`/robots.txt`：** `<ADMIN_PATH>`・`/setup`・`/api/`・`/metrics` を動的に拒否し、サイトマップの場所を示し、`robots_extra` を検証します。`index_site` 無効時は全体に `Disallow: /` と `X-Robots-Tag: noindex` を適用します。
- **`/rss.xml` と `/atom.xml`：** RSS 2.0 および Atom フィードを `<link rel="alternate">` とともに配信します。
- **`/.well-known/security.txt` と `/llms.txt`：** SEO 設定有効時に配信されます。
- **IndexNow：** 重複排除とバックオフを備えたバックグラウンドワーカーが `https://api.indexnow.org/indexnow` へ公開・更新・削除通知を送信し、`/{key}.txt` でキー検証に応答します。

## 4. 内蔵 1200x630 OG 画像ジェネレーター

カバー画像未設定の記事とプロジェクトには、アクティブテーマ配色と PCB パターンを使った PNG カードを自動生成し、タイトルハッシュ・テーマ・バージョン単位で `Cache-Control: public, max-age=31536000, immutable` を付与してキャッシュします。

日本語（`ja`）など埋め込み Go フォント（`gobold.TTF` / `gomono.TTF`）に含まれない文字に対しては、`internal/seo/ogimage.go` が `sfnt.Font.GlyphIndex` でグリフ有無を判定し、キリル文字の音訳や ASCII スラッグ表記へフォールバックすることで、重い CJK フォントを追加せず「豆腐」文字化けを完全に防ぎます。

## 5. リダイレクトと 404 モニター

- ルーター前のリダイレクトミドルウェアがキャッシュ済み `301`・`302`・`410` ルールを処理し、公開記事の `slug` 変更時には `301` を自動作成し、ループや 3 ホップ超のチェーンを阻止します。
- 存在しない `GET` パスは `noindex` 付き `404`/`410` ページを表示し、`.php` / `wp-*` / `.env` 等の自動スキャンを除外した上で正当なリンク切れを上限付きリングに記録し、管理画面から 1 クリックでリダイレクト化できます。

## 6. 管理 SEO コンソール（`/_sysadmin/seo`）

`<ADMIN_PATH>/seo` の全 7 タブは 5 テーマ対応・CSRF 保護付きです：

1. **概要と監査：** サイト全体の SEO スコアと優先修正項目（説明文欠落/文字数外、タイトル/説明重複、カバー/alt 不足、内部リンク切れ/ゼロ、短文記事、未音訳スラッグ、誤 `noindex`）。
2. **グローバル設定：** タイトルテンプレート（`%title% - %site%`）、既定説明文・OG 画像、Twitter アカウント、`index_site` スイッチ、ライブプレビュー。
3. **リダイレクト：** CRUD 管理、CSV インポート/エクスポート、ヒット数集計、ループ検査。
4. **404 モニター：** リファラーホスト付き未検出パス一覧とリダイレクト作成ボタン。
5. **Sitemap / Robots / IndexNow：** 生成内容プレビュー、全 URL 一括 ping ボタン、送信履歴。
6. **サイト認証：** Google・Bing・Yandex の確認コード入力。
7. **Cloudflare キャッシュ：** API トークン接続時は記事公開時の自動パージおよび主要ルートの手動パージを実行できます。
