import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button, Card, Pagination, Space, Tag, Typography } from 'antd';
import { CheckCircleFilled, ReloadOutlined, RightOutlined } from '@ant-design/icons';
import { Link } from 'react-router-dom';
import { apiRequest, formatBytes } from './api';
import { useI18n, type TxFn } from './i18n';

interface OverviewTask {
  kind: 'offline' | 'nodeRenewal' | 'nodeQuota' | 'core' | 'quota' | 'clientExpiry' | 'certificateError' | 'certificateExpiry';
  id: string;
  name: string;
  urgent: boolean;
  time?: number;
  used?: number;
  limit?: number;
}

function taskLink({ kind, id }: OverviewTask) {
  const target = encodeURIComponent(id);
  if (kind === 'core' || kind === 'offline' || kind === 'nodeRenewal' || kind === 'nodeQuota') return `/nodes/${target}`;
  if (kind === 'quota' || kind === 'clientExpiry') return `/clients?clientId=${target}`;
  return `/certificates?certificateId=${target}`;
}

function taskDetail(task: OverviewTask, tx: TxFn) {
  const date = task.time ? new Date(task.time).toLocaleString() : '';
  switch (task.kind) {
    case 'offline': return tx(`最后在线 ${date}`, `Last seen ${date}`);
    case 'core': return tx('检查内核状态和日志', 'Check core status and logs');
    case 'certificateError': return tx('检查签发或续期错误', 'Review issuance or renewal error');
    case 'nodeRenewal': return `${task.urgent ? tx('到期或逾期', 'Due or overdue') : tx('即将续费', 'Renew soon')} · ${new Date(task.time!).toISOString().slice(0, 10)} UTC`;
    case 'nodeQuota':
    case 'quota': return `${tx(task.urgent ? '额度已用尽' : '已用 ≥ 80%', task.urgent ? 'Exhausted' : '≥ 80% used')} · ${formatBytes(task.used ?? 0)} / ${formatBytes(task.limit ?? 0)}`;
    default: return task.urgent ? tx(`已到期 ${date}`, `Expired ${date}`) : tx(`即将到期 ${date}`, `Expires ${date}`);
  }
}

const pageSize = 5;

export default function OverviewTasks() {
  const { tx } = useI18n();
  const [filter, setFilter] = useState<OverviewTask['kind'] | 'all'>('all');
  const [page, setPage] = useState(1);
  const { data: tasks = [], isLoading, isError, refetch, isFetching } = useQuery({
    queryKey: ['overview-tasks'],
    queryFn: () => apiRequest<OverviewTask[]>('/api/overview/tasks'),
    refetchInterval: 30_000,
  });
  const labels = {
    all: tx('全部', 'All'), offline: tx('节点离线', 'Offline'), core: tx('内核异常', 'Core errors'),
    nodeRenewal: tx('服务器续费', 'Server renewal'), nodeQuota: tx('服务器月流量', 'Server quota'),
    quota: tx('客户端额度', 'Client quota'), clientExpiry: tx('客户端到期', 'Client expiry'),
    certificateError: tx('证书异常', 'Certificate errors'), certificateExpiry: tx('证书到期', 'Certificate expiry'),
  };
  const matches = (kind: keyof typeof labels) => kind === 'all' ? tasks : tasks.filter((task) => task.kind === kind);
  const filtered = matches(filter);
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / pageSize)));
  if (!isLoading && !isError && tasks.length === 0) {
    return (
      <div className="mcui-task-bar-ok">
        <Space size={8}>
          <CheckCircleFilled style={{ color: 'var(--mcui-success)' }} />
          <Typography.Text strong style={{ fontSize: 13 }}>
            {tx('运维待办', 'Action items')}
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
            {tx('全部节点、客户端配额与证书状态正常', 'All nodes, client quotas, and certificates look healthy')}
          </Typography.Text>
        </Space>
        <Button
          type="text"
          size="small"
          icon={<ReloadOutlined spin={isFetching} />}
          onClick={() => refetch()}
        >
          {tx('刷新', 'Refresh')}
        </Button>
      </div>
    );
  }

  return (
    <Card
      className="mcui-card"
      size="small"
      loading={isLoading}
      title={
        <Space size={8}>
          <span>{tx('运维待办', 'Action items')}</span>
          {!isError && !isLoading && (
            <Tag color={tasks.some((t) => t.urgent) ? 'error' : 'warning'} style={{ marginInlineEnd: 0 }}>
              {tasks.length}
            </Tag>
          )}
        </Space>
      }
      extra={
        <Button
          type="text"
          size="small"
          icon={<ReloadOutlined spin={isFetching} />}
          onClick={() => refetch()}
        >
          {tx('刷新', 'Refresh')}
        </Button>
      }
    >
      {isError ? (
        <Alert type="warning" showIcon title={tx('待办加载失败，请刷新重试。', 'Could not load action items. Refresh to retry.')} />
      ) : (
        <Space orientation="vertical" size={10} style={{ width: '100%' }}>
          <Space wrap size={6}>
            {(Object.keys(labels) as (keyof typeof labels)[]).map((kind) => {
              const count = matches(kind).length;
              if (!count && filter !== kind) return null;
              return (
                <Button
                  key={kind}
                  size="small"
                  shape="round"
                  type={filter === kind ? 'primary' : 'default'}
                  aria-pressed={filter === kind}
                  onClick={() => {
                    setFilter(kind);
                    setPage(1);
                  }}
                >
                  {labels[kind]} · {count}
                </Button>
              );
            })}
          </Space>
          {!filtered.length ? (
            <Typography.Text type="secondary">{tx('该类待办已清空', 'No items left in this category')}</Typography.Text>
          ) : (
            <div className="mcui-task-list">
              {filtered.slice((current - 1) * pageSize, current * pageSize).map((task) => (
                <Link
                  key={`${task.kind}:${task.id}:${task.name}`}
                  to={taskLink(task)}
                  className="mcui-task-row"
                >
                  <Tag color={task.urgent ? 'error' : 'warning'} style={{ marginInlineEnd: 0 }}>
                    {labels[task.kind]}
                  </Tag>
                  <span className="mcui-task-row-title" title={task.name}>
                    {task.name}
                  </span>
                  <span className="mcui-task-row-detail mono">{taskDetail(task, tx)}</span>
                  <RightOutlined style={{ fontSize: 11, color: 'var(--mcui-text-secondary)', flexShrink: 0 }} />
                </Link>
              ))}
            </div>
          )}
          <Pagination
            align="end"
            hideOnSinglePage
            showSizeChanger={false}
            size="small"
            simple
            current={current}
            total={filtered.length}
            pageSize={pageSize}
            onChange={setPage}
          />
        </Space>
      )}
    </Card>
  );
}
