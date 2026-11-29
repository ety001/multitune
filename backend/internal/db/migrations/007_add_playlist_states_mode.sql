-- 歌单播放记忆点增加 mode 字段（按歌单记忆播放顺序，不再全局统一）
ALTER TABLE playlist_states ADD COLUMN mode TEXT CHECK (mode IS NULL OR mode IN ('order', 'random', 'single-loop'));
