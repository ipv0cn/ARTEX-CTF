-- Materialize the frozen company egress snapshot as ordinary task_scope grants.
--
-- Company management is retired. Historically an operator approved a company on
-- a task by writing task_scope(kind='company', approved_by_operator=true), and
-- the concrete domains/CIDRs that grant covered were frozen into
-- task_scope_egress at that approval (inventory added later never widened it).
-- TaskEgressGrants unioned those frozen rows with the task's own approved
-- task_scope rows; after this change task_scope is the only egress authority, so
-- this migration copies exactly the frozen rows of operator-approved company
-- grants into per-task manual task_scope rows:
--
--   * only task_scope_egress rows of a company approved on that task
--     (task_scope kind='company', approved_by_operator=true, same company_id)
--     are copied; agent/Turbo rows grant nothing and are skipped;
--   * a frozen domain becomes task_scope kind='root_domain' (domain = value);
--     a frozen CIDR becomes kind='cidr' (net = value::cidr);
--   * every row is source='manual', approved_by_operator=true, expanded=false,
--     port=0.
--
-- Nothing is widened: a company_scope rule added after the approval is not
-- copied, because it was never part of the enforced egress snapshot. The legacy
-- tables, columns and old migrations stay untouched. The insert is idempotent
-- (ON CONFLICT DO NOTHING against uq_task_scope_v3), reads only existing rows
-- and is guarded so a database without the retired tables simply skips it.
DO $$
BEGIN
    IF to_regclass('task_scope_egress') IS NULL OR to_regclass('task_scope') IS NULL THEN
        RETURN;
    END IF;

    INSERT INTO task_scope(task_id, kind, domain, net, value, port, source, reason, expanded, approved_by_operator)
    SELECT e.task_id,
           'root_domain',
           e.value,
           NULL,
           NULL,
           0,
           'manual',
           'migrated from frozen company egress snapshot',
           false,
           true
    FROM task_scope_egress e
    JOIN task_scope ts
      ON ts.task_id = e.task_id
     AND ts.kind = 'company'
     AND ts.company_id = e.company_id
     AND ts.approved_by_operator = true
    WHERE e.company_id IS NOT NULL
      AND e.kind = 'domain'
      AND COALESCE(e.value, '') <> ''
    ON CONFLICT DO NOTHING;

    INSERT INTO task_scope(task_id, kind, domain, net, value, port, source, reason, expanded, approved_by_operator)
    SELECT e.task_id,
           'cidr',
           NULL,
           e.value::cidr,
           NULL,
           0,
           'manual',
           'migrated from frozen company egress snapshot',
           false,
           true
    FROM task_scope_egress e
    JOIN task_scope ts
      ON ts.task_id = e.task_id
     AND ts.kind = 'company'
     AND ts.company_id = e.company_id
     AND ts.approved_by_operator = true
    WHERE e.company_id IS NOT NULL
      AND e.kind = 'cidr'
      AND COALESCE(e.value, '') <> ''
    ON CONFLICT DO NOTHING;
END $$;
