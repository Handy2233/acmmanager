-- job_ready 和 job_expired 负责领取作业。按目标去重只需查询在途作业，
-- 避免每检查一个账号都重新扫描已完成的同步历史。
CREATE INDEX job_active_target ON job (kind, (payload->>'targetId'))
    WHERE status IN ('queued','running');

-- 终态失败以 run_after 记录失败时间，用于调度退避和同步状态统计。
CREATE INDEX job_failure_time ON job (run_after DESC)
    WHERE status='failed';
