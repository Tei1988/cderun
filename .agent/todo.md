# TODO / Backlog

AI 開発エージェントが個別タスクとして着手できるよう構造化したバックログ。

## エージェント向け共通ルール

- 着手前に必ず `AGENTS.md` → `docs/guidelines/working-guide.md`を読むこと（環境構築は `bash scripts/setup-agent-env.sh`）
- **Spec-First**: 「仕様変更あり」のタスクは対応する `docs/features/*.md` の更新が完了条件に含まれる
- テスト追加・修正時は `docs/testing/` 以下のドキュメント（特に `organization.md` の命名規則）を遵守
- 各タスクは自己完結している。原則 1 タスク = 1 PR とし、「完了条件」をすべて満たすこと
- 記録のファイルパス・行番号は T01〜T39 が 2026-06-04 時点、T40〜T67 が 2026-07-03 時点（2026-07-06 の main マージ後に再検証済み）、T68 以降が 2026-07-06 時点のコードベースで検証済み（ずれていたら grep で再特定すること）

## タスク一覧（サマリ）

| ID | タイトル | 種別 | 優先度 | 規模 | 仕様変更 | ステータス |
| --- | --- | --- | --- | --- | --- | --- |
| T01 | TTY 経由実行でターミナルが強制終了する問題の調査 | 調査 | 高 | ? | - | DONE |
| T05 | `CLIOptions` の `Set` フィールドをポインタ型に統一 | リファクタ | 高 | 中 | - | DONE |
| T06 | `--cderun-*` フラグのボイラープレートをコード生成化 | リファクタ | 中 | 大 | - | DONE |
| T07 | `preprocessArgs` の引数ホイスト簡略化 | リファクタ | 中 | 中 | あり | DONE |
| T09 | `AttachContainer`（Docker）の stdin エラー握りつぶし修正 | バグ | 低 | 小 | - | DONE |
| T11 | 未知の `{{...}}` ディレクティブをエラーにする | 挙動変更 | 中 | 中 | あり | DONE |
| T12 | `IsRetryablePullError` を型付きエラー判定に移行 | 改善 | 中 | 小 | - | DONE |
| T14 | `Phase N` コメント前後の整理 | クリーンアップ | 低 | 小 | - | DONE |
| T15 | containerd `AttachContainer` のポーリング排除 | 改善 | 低 | 小 | - | DONE |
| T16 | ランタイム未対応機能の事前バリデーション | 改善 | 中 | 中 | - | DONE |
| T18 | `ci.yaml` のアクションをコミットハッシュ固定 | CI | 高 | 小 | - | DONE |
| T19 | CI の Go バージョン指定を `go.mod` に一本化 | CI | 低 | 小 | - | DONE |
| T20 | ランタイムテストを実ランタイムに接続する（既存 containerd ジョブの是正 + Docker / Podman 追加） | CI | 高 | 中 | - | DONE |
| T21 | イメージ事前取得フラグ（`--prefetch`） | 機能 | 中 | 中 | あり | DONE |
| T22 | orphan コンテナのクリーンアップ（`--prune`） | 機能 | 中 | 大 | あり | DONE |
| T23 | `--group-add` フラグの追加 | 機能 | 高 | 小 | あり | DONE |
| T24 | `--shm-size` フラグの追加 | 機能 | 高 | 小 | あり | DONE |
| T25 | `--init` フラグの追加 | 機能 | 高 | 小 | あり | DONE |
| T26 | `--pid` フラグの追加 | 機能 | 高 | 小 | あり | DONE |
| T27 | `--read-only` フラグの追加 | 機能 | 高 | 小 | あり | DONE |
| T28 | `--ulimit` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T29 | `--security-opt` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T30 | `--sysctl` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T32 | `--dns-search` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T33 | `--dns-option` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T34 | `--ipc` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T35 | `--gpus` フラグの追加 | 機能 | 中 | 中 | あり | DONE |
| T36 | `--cgroupns` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T37 | `--pids-limit` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T38 | `--cpu-shares` / `--cpuset-cpus` / `--cpuset-mems` フラグの追加 | 機能 | 中 | 小 | あり | DONE |
| T39 | `--restart` フラグの追加 | 機能 | 低 | 小 | あり | DONE |
| T40 | containerd: コマンド指定時にイメージの ENTRYPOINT が消失する | バグ | 高 | 中 | - | DONE |
| T41 | snapshot 一時ディレクトリが `os.Exit` によりリークする | バグ | 高 | 小 | - | DONE |
| T42 | 空文字サブコマンドで nil panic | バグ | 高 | 小 | - | DONE |
| T43 | attach エラー分岐で hang-timeout 0 が「即時タイムアウト」になる | バグ | 高 | 小 | - | DONE |
| T44 | `preprocessArgs` のフラグ lookup が機能せずサブコマンドを誤認する | バグ | 高 | 小 | - | DONE |
| T45 | containerd: cap-add / cap-drop / dns / add-host が黙って無視される | セキュリティ | 高 | 中 | - | DONE |
| T46 | 設定レイヤーのマージで `BaseDir` が汚染される | バグ | 中 | 小 | - | DONE |
| T47 | エラー時にコンテナの exit code が破棄される | 改善 | 中 | 中 | あり | DONE |
| T48 | Docker AutoRemove と `WaitContainer` の競合で exit code が失われる | バグ | 中 | 中 | - | DONE |
| T49 | Docker 明示 Remove で匿名ボリュームがリークする | バグ | 中 | 小 | - | DONE |
| T50 | pull ポリシーの未知値が `always` として動作する | 改善 | 中 | 小 | - | DONE |
| T51 | containerd: `volume` / `tmpfs` マウントが不正な OCI spec になる | バグ | 中 | 小 | - | DONE |
| T52 | コンテナ起動前後のシグナルハンドリングの隙間（SIGHUP 含む） | 改善 | 中 | 中 | あり | DONE |
| T53 | 引数ホストの `--` エスケープ対応 | 挙動変更 | 中 | 小 | あり | SUPERSEDED BY T81 |
| T54 | 環境変数の bool/int/float パース失敗が黙殺される | 改善 | 中 | 小 | - | DONE |
| T55 | CLI `--device` が不正な perms を黙認する | 改善 | 低 | 小 | - | DONE |
| T56 | ポート番号の範囲検証（0 / 負数 / 65535 超） | 改善 | 低 | 小 | - | DONE |
| T57 | `{{file:...}}` のサブパス許可と設定ファイルの信頼境界 | セキュリティ | 中 | 中 | あり | DONE |
| T58 | ランタイム自動検出が substring マッチで誤検出し得る | 改善 | 低 | 小 | - | DONE |
| T59 | クリーンアップ用 `RemoveContainer` にタイムアウトがない | 改善 | 低 | 小 | - | DONE |
| T60 | duration オプションが式解決エラーを握りつぶす | 改善 | 低 | 小 | - | DONE |
| T61 | Docker attach: stdin エラー時に出力を drain せず切断する | 改善 | 低 | 小 | - | DONE |
| T62 | containerd: `ioWait` 削除の競合と attach 順序契約の明文化 | 改善 | 低 | 小 | - | DONE |
| T63 | CI と `docs/testing/` のカバレッジ・パイプライン乖離の解消 | CI | 中 | 中 | - | DONE |
| T64 | CLI help / Makefile の文字列修正（containerd・mask-all 反映） | クリーンアップ | 低 | 小 | - | DONE |
| T65 | dead code 削除・小規模クリーンアップ一括 | クリーンアップ | 低 | 小 | - | DONE |
| T66 | テスト専用ヘルパーを `_test.go` に移動 | クリーンアップ | 低 | 小 | - | DONE |
| T67 | 早期ロガー初期化がフォーマット指定を無視し、不正レベルを黙殺する | 改善 | 低 | 小 | - | DONE |
| T68 | dry-run ゴールデンテスト基盤（L2） | テスト | 高 | 中 | - | DONE |
| T79 | ゴールデンテストの必須ケース追加（T44 判別およびT81ホイスト動作） | テスト | 中 | 小 | - | DONE |
| T69 | registry 駆動の優先順位マトリクステスト生成（L1） | テスト | 高 | 中 | - | DONE |
| T70 | `ContainerRuntime` コンフォーマンススイート（L3） | テスト | 高 | 大 | - | DONE |
| T71 | mutation testing の導入 | テスト/CI | 中 | 中 | - | - |
| T72 | 既存 coverage 系テストの段階的整理・吸収 | クリーンアップ | 低 | 大 | - | - |
| T73 | ソースコード内コメントの英語化 + `ContainerConfig` の変換契約コメント追加 | クリーンアップ | 中 | 小 | - | DONE |
| T74 | containerd がLinux専用であることをドキュメントに明記 | ドキュメント | 低 | 小 | - | DONE |
| T75 | Mac環境でのNested Execution セットアップガイドの作成 | ドキュメント | 中 | 小 | - | DONE |
| T76 | T42修正後のパニックテストを `assert.NotPanics` + エラー検証に更新 | バグ | 高 | 小 | - | DONE |
| T77 | OverlayFS/GroupAdd 自動付与がコンテナ内テスト実行に干渉する問題の修正 | バグ | 高 | 中 | - | DONE |
| T78 | `buildContainerConfig` をマウント処理ごとにサブ関数へ分割 | リファクタ | 中 | 小 | - | DONE |
| T80 | コンテナ作成前に ContainerConfig をデバッグログ出力 | 改善 | 低 | 小 | - | DONE |
| T81 | 引数ホイストにおけるダブルダッシュ（`--`）の制限廃止、およびイコール指定（`=`）制約の廃止（スペース区切りのサポート） | 改善 | 高 | 中 | あり | DONE |
| T82 | デフォルトログレベルのerror化 | 改善 | 高 | 小 | - | DONE |
| T83 | コンテナ起動成否によるログ重要度再分類およびアタッチ・終了関連 of ロジック・テスト修正 | 改善 | 高 | 中 | - | DONE |
| T84 | containerd アダプタのクライアント抽象化によるユニットテストのモック化とカバレッジ向上 | 改善 | 中 | 大 | - | DONE |
| T86 | ゴールデンテスト（L2: Golden Tests）の複合シナリオの追加 | テスト | 低 | 小 | - | DONE |
| T87 | Nested Execution Control Socket — Phase 1: プロトコル・ソケット配線 | 機能 | 中 | 中 | あり | DONE |
| T88 | Nested Execution Control Socket — Phase 2: Docker向け非対話実行の疎通 | 機能 | 中 | 中 | あり | DONE |
| T89 | Nested Execution Control Socket — Phase 3: 対話実行（Attach/Signal/Resize） | 機能 | 中 | 中 | あり | DONE |
| T90 | Nested Execution Control Socket — Phase 4: nerdctl（CLIベース）非対話実行対応 | 機能/セキュリティ | 中 | 中 | あり | DONE |
| T91 | Nested Execution Control Socket — Phase 5: 他APIベースエンジン対応・セキュリティポリシー・macOS検証 | 機能/セキュリティ | 中 | 中 | あり | DONE |
| T92 | `{{file:...}}` / `{{find_dir:...}}` に `:-default` フォールバック構文を追加 | 機能 | 中 | 小 | あり | DONE |
| T93 | `--engine` の導入（`--runtime` は非推奨エイリアスとして温存） | 機能 | 高 | 大 | あり | DONE |
| T94 | OCI ランタイム指定フラグ `--oci-runtime` の追加 | 機能 | 高 | 小 | あり | DONE |
| T95 | `--runtime` の意味を OCI ランタイム側へ切り替え | 破壊 | 中 | 小 | あり | DONE |
| T96 | Control Socket サーバのリクエスト context を接続の生存に紐づける | バグ | 高 | 小 | - | DONE |
| T97 | Control Socket サーバの accept ループ堅牢化とアイドルタイムアウト | バグ | 中 | 小 | - | DONE |
| T98 | Control Socket ハンドラの共通化とエラー処理方針の統一 | リファクタ | 中 | 小 | - | DONE |
| T99 | テストファイル命名規約の強制（親タスク） | クリーンアップ | 高 | 大 | - | DONE |
| T100 | テストファイル命名規約の明文化と lint / CI ゲートの追加 | クリーンアップ | 高 | 小 | - | DONE |
| T101 | `internal/config` のテストファイルリネームと重複削除 | クリーンアップ | 高 | 中 | - | DONE |
| T102 | `internal/command` のテストファイルリネームと重複削除 | クリーンアップ | 高 | 中 | - | DONE |
| T103 | `internal/runtime` のテストファイルリネームと重複削除 | クリーンアップ | 高 | 中 | - | DONE |
| T104 | ネスト実行で `{{BASE_HOME}}` 由来のマウント source が OverlayFS upperdir で汚染される | バグ | 高 | 小 | あり | DONE |
| T105 | 実ランタイムテストおよびコンフォーマンスハーネスのドキュメント更新 | ドキュメント | 中 | 小 | - | DONE |
| T106 | 実ランタイムテストのソケット解決とコンテナ後片付けの修正 | バグ | 中 | 小 | - | DONE |
| T107 | 実 nerdctl CLI を共通ランタイムテストに追加 | テスト/CI | 高 | 中 | - | - |
| T108 | Docker CLI アダプタと実バイナリテストを追加 | 機能/テスト | 中 | 中 | あり | - |
| T109 | Podman CLI アダプタと実バイナリテストを追加 | 機能/テスト | 中 | 中 | あり | - |
| T110 | gosec の指摘を解消 | 改善 | 高 | 中 | - | - |
| T111 | errcheck・errorlint・exhaustive の指摘を解消 | 改善 | 高 | 中 | - | - |
| T112 | staticcheck の指摘を解消 | 改善 | 中 | 中 | - | - |
| T113 | config の modernize 指摘を解消 | 改善 | 中 | 中 | - | - |
| T114 | config 以外の modernize 指摘を解消 | 改善 | 中 | 中 | - | - |
| T115 | config の testifylint 指摘を解消 | 改善 | 中 | 中 | - | - |
| T116 | config 以外の testifylint 指摘を解消 | 改善 | 中 | 中 | - | - |
| T117 | nerdctl CLI の非対話起動と標準出力・標準エラーの接続を修正 | バグ | 高 | 中 | - | - |
| T118 | nerdctl CLI のパイプ入力と対話起動を修正 | バグ | 高 | 中 | - | - |
| T119 | nerdctl の再起動時に Attach 対象タスクの終了コードを保持 | バグ | 高 | 中 | - | - |

---

## T71: mutation testing の導入

- 種別: テスト / CI
- 優先度: 中
- 指標と運用方針: [テスト戦略の指標](../docs/testing/strategy.md#6-指標)
- 現状: CI、Makefile、スクリプトに mutation testing の実行設定がない。

### 方針

- ツールは gremlins 等の Go 用 mutation testing ツールから選定（メンテナンス状況を確認して決定）
- 対象はまず `internal/config`（解決ロジック）と `internal/command`（引数解析）に絞る
- 実行は夜間 / 週次の CI ジョブ（PR ごとには回さない。遅いため）
- 初回実行の結果（ベースライン score と生き残ミュータント一覧）を記録し、上位の生き残りを T68/T69 のケース追加にフィードバックする

### 完了条件

- 夜間 CI ジョブとして mutation testing が動き、score がログ等で確認できる
- ベースラインが記録され、`docs/testing/strategy.md` の指標運用と整合している

---

## T72: 既存 coverage 系テストの段階的整理・吸収

- 種別: クリーンアップ（継続タスク）
- 優先度: 低
- 対象: `rg --files -g '*coverage*test.go'` で列挙
- 移行方針: [テスト戦略の既存 coverage 系テストの移行方針](../docs/testing/strategy.md#7-既存テストの移行方針)
- 現状: 対象ファイルが残っている。置き換え前後の検出力の比較には T71 のベースラインが必要。

### 方針

- 1 領域ずつ、仕様を参照する L1/L2 テストへ移行する。
- T71 の mutation testing で検出力を比較してから旧テストを削除する。

### 完了条件（領域ごと）

- 対象領域の `*coverage*` ファイルが消え、対応する振る舞いテストが仕様参照コメント付きで存在する
- mutation score が置き換え前より悪化していない

---

## T107: 実 nerdctl CLI を共通ランタイムテストに追加

- 前提: T117 で非対話実行と出力・終了コード、T118 で標準入力の契約を満たすこと。
- 対象: `internal/runtime`、`internal/command`、`scripts/test-runtime.sh`、CI のランタイムジョブ。
- ホストの実 `nerdctl` と containerd を使い、既存の共通ライフサイクルと CLI E2E を実行する。CI は利用するバイナリのバージョンを記録する。
- CLI E2E は既存の共通ケースを再利用する。engine ごとに対応が異なる機能は、対応する結果または明示的なエラーを検証する。
- 非対話ネスト実行では、子コンテナの起動に加えて Control Socket 経由でホストの `nerdctl` に処理を委譲したことを確認する。
- 完了条件: 既存の実ランタイムジョブと同じ条件で CI が実行し、共通ケースと nerdctl 固有ケースが通る。必要なバイナリやデーモンが使えない場合は CI を失敗させる。

---

## T108: Docker CLI アダプタと実バイナリテストを追加

- 前提: T107 の共通テストの構成を再利用できること。
- ホストの `docker` コマンドに処理を委譲する経路を追加する。対応機能と CLI 経路の選択方法を [マルチランタイム仕様](../docs/features/multi-runtime-support.md) に記載する。
- 完了条件: cderun から実 `docker` バイナリを呼び、共通ライフサイクル、CLI E2E、Docker CLI 固有の引数処理を検証する。

---

## T109: Podman CLI アダプタと実バイナリテストを追加

- 前提: T108 で使った共通テストを再利用できること。
- ホストの `podman` コマンドに処理を委譲する経路を追加する。対応機能と CLI 経路の選択方法を [マルチランタイム仕様](../docs/features/multi-runtime-support.md) に記載する。
- 完了条件: cderun から実 `podman` バイナリを呼び、共通ライフサイクル、CLI E2E、rootless での実行を含む Podman CLI 固有ケースを検証する。

---

## T110: gosec の指摘を解消

- 対象: 全パッケージ。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- 入力検証と権限境界を確認し、挙動変更が必要な場合は仕様と回帰テストを先に確認する。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T111: errcheck・errorlint・exhaustive の指摘を解消

- 対象: 全パッケージ。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- 失敗時の戻り値、後処理、ラップされたエラーと列挙値の扱いを検証する。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T112: staticcheck の指摘を解消

- 対象: 全パッケージ。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- 条件式の評価順とエラー時の挙動を維持する。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T113: config の modernize 指摘を解消

- 対象: internal/config 配下。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- 自動修正の差分を確認し、ポインタの共有や初期値の意味を維持する。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T114: config 以外の modernize 指摘を解消

- 対象: internal/config 以外の全パッケージ。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- エラー型の判定と制御フローを維持する。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T115: config の testifylint 指摘を解消

- 対象: internal/config 配下。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- 期待値と検証項目を維持し、require による早期終了の影響を確認する。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T116: config 以外の testifylint 指摘を解消

- 対象: internal/config 以外の全パッケージ。Go 1.27.5、golangci-lint v2.16.0 で対象ルールの指摘を再確認する。
- 期待値を維持し、別 goroutine 内での FailNow と後処理の漏れを防ぐ。
- 完了条件: lint 設定とテストを弱めずに対象範囲の該当指摘を解消し、全体テストが通り、全体 lint で新規指摘がないこと。

---

## T117: nerdctl CLI の非対話起動と標準出力・標準エラーの接続を修正

- 対象: `internal/runtime/nerdctl.go` と関連テスト。実行順序は `internal/command/root.go` と Control Socket 経由の呼び出しも確認する。
- `nerdctl attach` と `nerdctl start` を別プロセスとして実行している。上流の [nerdctl コマンドリファレンス](https://github.com/containerd/nerdctl/blob/main/docs/command-reference.md#-nerdctl-attach) では、`start --attach` を使わずに起動したコンテナへの Attach は非対応とされている。
- stdin と TTY を使わない実行で、コンテナ起動と出力の接続を `nerdctl start --attach` で協調させる。ストリームを接続せずに使うライフサイクル、起動エラー、キャンセル後の後片付けも検証する。
- 完了条件: 実バイナリを使った再現ケースで、短命なコマンドの標準出力、標準エラー、非ゼロ終了コードを確認する。Control Socket 経由でも非対話コマンドの出力と終了コードが届く。

---

## T118: nerdctl CLI のパイプ入力と対話起動を修正

- 前提: T117 の非対話テストと実バイナリの検証環境を再利用する。
- nerdctl v2.4.2 の [起動処理](https://github.com/containerd/nerdctl/blob/v2.4.2/pkg/containerutil/containerutil.go#L243-L259) と [ストリーム選択](https://github.com/containerd/nerdctl/blob/v2.4.2/pkg/taskutil/taskutil.go#L245-L255) では、`start --attach --interactive` でも TTY なしの stdin が対象に含まれない。
- `nerdctl run --interactive` など、上流が stdin を接続する経路を実バイナリで確認する。その上で、コンテナ ID の追跡、EOF、終了コード、キャンセル時の削除を維持できる起動方法を実装する。
- 完了条件: 実バイナリで、パイプのデータと EOF がコンテナに届き、コマンドの終了コードが返ることを確認する。TTY 実行とキャンセル後の後片付けも確認する。共通テストと CI への組み込みは T107 で行う。

---

## T119: nerdctl の再起動時に Attach 対象タスクの終了コードを保持

- `nerdctl start --attach` は対象タスクの非ゼロ終了をエラーにするが、nerdctl v2.4.2 の [複数コンテナ向け処理](https://github.com/containerd/nerdctl/blob/v2.4.2/pkg/idutil/containerwalker/containerwalker.go#L77-L94) がエラーを文字列に集約する。その後の `nerdctl wait` はコンテナ ID から現在のタスクを引き直すため、再起動すると元の出力に対応する終了コードを取得できない場合がある。
- 対象タスクの終了イベントまたは CLI が提供する機械可読な手段で、そのタスクの終了結果を取得する。ワークロードの stderr と nerdctl 本体の起動エラーを区別できることを検証する。
- 完了条件: `on-failure` でタスクが再起動しても、最初に Attach したタスクの標準出力・標準エラーと終了コードが一致する。起動失敗は引き続き実行エラーとして報告する。
