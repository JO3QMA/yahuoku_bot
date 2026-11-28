# ADR 0005: Stage3 lookup_spec に自前 SearXNG を導入する

## Status

Accepted

## Context

Stage3 の `lookup_spec` は、これまで OpenAI 互換 API の **AGENT モデル**へ再度問い合わせ、モデル記憶のみで型番・固定仕様を補完していた。

- 1 回の `lookup_spec` ごとに AGENT モデル 1 呼び出し（最大 `OPENAI_MAX_SEARCH_CALLS` 回）が発生し、コストが高い。
- 精度はモデルの学習データに依存し、最新の型番表やメーカー仕様ページを参照できない。
- Stage3 本体（tool loop）も AGENT モデルを使うため、検索だけで最大 2×`OPENAI_MAX_SEARCH_CALLS` 回の高価な呼び出しが重なる。

## Decision

1. **Compose に SearXNG**（`searxng/searxng`、内部ネットワークのみ）を追加し、JSON 形式で検索する。
2. **`internal/infrastructure/search`** に `Searcher` インターフェースと SearXNG クライアントを置き、上位 N 件のスニペットと上位 M ページの本文（HTML→プレーンテキスト、サイズ上限あり）をエビデンスとする。
3. 要約は **`OPENAI_MODEL_LOOKUP`（未設定時は `OPENAI_MODEL`）** の軽量モデルで行い、AGENT モデルは Stage3 の tool loop と最終 JSON のみに使う。
4. **キャッシュ**: 正規化 query + `field_key` をキーに 30 日 TTL。メモリ LRU に加え、任意で `LOOKUP_CACHE_PATH` へ JSON 永続化（Watch 用 rqlite とは用途が異なるため流用しない）。
5. **フォールバック**: `SEARXNG_URL` 未設定、または SearXNG/取得失敗時は従来どおりモデル知識ベースの lookup に退行し警告ログを出す。
6. **`OPENAI_MAX_SEARCH_CALLS`** のカウント規則は従来どおり（成功時のみ加算、上限到達時はエラー）。

## Consequences

- 典型的な 1 商品あたり、lookup 由来の AGENT モデル呼び出しは **最大 3 回 → 0 回**（tool loop は残る）。代わりに lookup あたり軽量モデル 1 回 + 自前 HTTP が増える。
- 参照 URL を要約に含め、Stage3 が根拠をたどりやすくなる。
- SearXNG のエンジン可用性・レートに依存する。内部専用と limiter 無効で運用し、障害時はフォールバックで Bot 停止を避ける。