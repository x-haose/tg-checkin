-- TG Checkin 数据库结构 —— 唯一真相。
-- 1) 给人看: 这里就是当前完整表结构。
-- 2) 给 sqlc 读: sqlc.yaml 的 schema 指向本文件, 据此生成强类型代码。
-- 3) 给应用用: 启动时幂等执行 (CREATE ... IF NOT EXISTS) 完成建表。
--
-- 桌面应用、改表不频繁: 暂不引入迁移框架。将来若需给已存在的库改列,
-- 再用 PRAGMA user_version 加一段版本化 ALTER 即可 (见 sqlite.go)。

CREATE TABLE IF NOT EXISTS tasks (
    id             TEXT    PRIMARY KEY,
    peer_id        INTEGER NOT NULL,
    title          TEXT    NOT NULL,
    username       TEXT    NOT NULL DEFAULT '',
    kind           TEXT    NOT NULL,
    members        INTEGER NOT NULL DEFAULT 0,
    status         TEXT    NOT NULL,
    time           TEXT    NOT NULL,
    frequency      TEXT    NOT NULL,
    weekdays       TEXT    NOT NULL DEFAULT '[]', -- JSON 数组, 如 [1,2,3]
    lang_code      TEXT    NOT NULL DEFAULT '',
    message        TEXT    NOT NULL DEFAULT '',
    jitter_seconds INTEGER NOT NULL DEFAULT 0,
    streak         INTEGER NOT NULL DEFAULT 0,
    enabled        INTEGER NOT NULL DEFAULT 1, -- 0/1 布尔
    next_run_at    INTEGER NOT NULL DEFAULT 0,
    topic_id       INTEGER NOT NULL DEFAULT 0,  -- forum 群话题 ID (0 = 整个群/General)
    topic_title    TEXT    NOT NULL DEFAULT '', -- 话题名称 (展示用)
    last_run_date  TEXT    NOT NULL DEFAULT '', -- 最近一次"已发送"的本地日期 YYYY-MM-DD (防重发)
    verify            INTEGER NOT NULL DEFAULT 0,    -- 是否开启回执验证 (0/1)
    success_words     TEXT    NOT NULL DEFAULT '[]', -- 成功词 JSON 数组 (验证开时必填)
    last_success_date TEXT    NOT NULL DEFAULT ''    -- 最近一次"确认成功"的本地日期 (算 streak 用)
    -- 列表顺序直接用 rowid (插入递增, 更新不变)
);

CREATE TABLE IF NOT EXISTS run_logs (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT    NOT NULL,
    at      INTEGER NOT NULL,
    kind    TEXT    NOT NULL DEFAULT 'sent', -- 事件类型: sent/send_failed/reply_unmatch/reply_match
    ok      INTEGER NOT NULL,
    message TEXT    NOT NULL DEFAULT '',
    reply   TEXT    NOT NULL DEFAULT '', -- 机器人/群回执原文 (签到结果校验用)
    err     TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_run_logs_task ON run_logs (task_id, at DESC);

CREATE TABLE IF NOT EXISTS account (
    id           INTEGER PRIMARY KEY CHECK (id = 1), -- 单行
    stage        TEXT    NOT NULL,
    user_id      INTEGER NOT NULL DEFAULT 0,
    phone        TEXT    NOT NULL DEFAULT '',
    display_name TEXT    NOT NULL DEFAULT ''
);
