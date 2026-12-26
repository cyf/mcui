import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button, Empty, Input, Pagination, Skeleton, Tag, Tooltip } from 'antd';
import { ClockCircleOutlined, DeleteOutlined, EditOutlined, HistoryOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { apiRequest } from '../api';
import { useI18n } from '../i18n';
import type { Profile, Remote } from './model';
import { path, queryKey, RemoteModal, resultLabel, type Action } from './RemoteActions';

const pageSize = 12;

export default function Remotes() {
  const { tx } = useI18n();
  const [action, setAction] = useState<Action>();
  const [page, setPage] = useState(1);
  const remotes = useQuery({ queryKey, refetchInterval: 60000, queryFn: ({ signal }) => apiRequest<Remote[]>(path, { signal }) });
  const profiles = useQuery({ queryKey: ['subscription-profiles'],
    queryFn: ({ signal }) => apiRequest<Profile[]>('/api/subscriptions/profiles', { signal }) });
  const failed = [remotes, profiles].filter(q => q.isError);
  const pending = remotes.isPending || profiles.isPending;
  const references = (id: number) => (profiles.data ?? []).filter(p => p.remoteIds?.includes(id)).map(p => `${p.name} #${p.id}`);
  const [search, setSearch] = useState('');
  const keyword = search.trim().toLowerCase();
  const items = (remotes.data ?? []).filter(r => !keyword || `${r.name} #${r.id} ${references(r.id).join(' ')}`.toLowerCase().includes(keyword));
  const current = Math.min(page, Math.ceil(items.length / pageSize) || 1);
  return (
    <div className="sc-catalog">
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          {tx('仅导入支持的节点：URI / Base64 → 原始链接，Clash proxies → Clash。',
            'Only supported nodes are imported: URI / Base64 → raw links, Clash proxies → Clash.')}
        </div>
        <div className="mcui-filter-bar">
          <Input allowClear value={search} placeholder={tx('搜索名称、ID 或引用方案', 'Search by name, ID or profile')}
            onChange={e => { setSearch(e.target.value); setPage(1); }} />
          <Button type="primary" icon={<PlusOutlined />} disabled={pending || !!failed.length} onClick={() => setAction({ kind: 'save' })}>
            {tx('新建远程订阅', 'New remote subscription')}
          </Button>
        </div>
      </div>
      {failed.length ? <Alert type="error" showIcon title={tx('无法加载订阅数据', 'Could not load subscriptions')}
        description={failed[0].error?.message} action={<Button onClick={() => failed.forEach(q => q.refetch())}>{tx('重试', 'Retry')}</Button>} />
        : pending ? <Skeleton active /> : !items.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={keyword ? tx('没有匹配项', 'No matches') : tx('暂无远程订阅', 'No remote subscriptions yet')} /> : <div>
          {items.slice((current - 1) * pageSize, current * pageSize).map(remote => {
            const refs = references(remote.id);
            const hint = refs.length ? tx('请先在以下方案中移除此订阅：', 'Unlink this subscription first: ') + refs.join(' · ') : undefined;
            return <div key={remote.id} className="sc-entry sc-remote">
              <div>
                <strong>{remote.name}</strong>
                <div className="sub-meta">{tx(`${remote.count} 个节点`, `Nodes: ${remote.count}`)} · {tx('更新于 ', 'Updated ')}
                  {new Date(remote.updatedAt).toLocaleString()}</div>
                <div className="sub-meta">
                  <Tag color={remote.failures ? 'error' : remote.lastResult === 'partial' ? 'warning' : 'default'}>{resultLabel(remote, tx)}</Tag>
                  {!!remote.failures && tx(`连续失败 ${remote.failures} 次`, `${remote.failures} consecutive failures`)}
                  {!!remote.lastAttemptAt && <div>{tx('上次尝试 ', 'Last attempt ')}{new Date(remote.lastAttemptAt).toLocaleString()}</div>}
                </div>
              </div>
              <div>
                <div>{remote.refreshMinutes ? tx(`每 ${remote.refreshMinutes} 分钟`, `Every ${remote.refreshMinutes} min`) : tx('手动刷新', 'Manual only')}</div>
                {!!remote.nextRefreshAt && <div className="sub-meta">{tx('下次 ', 'Next ')}{new Date(remote.nextRefreshAt).toLocaleString()}</div>}
                <div className="sub-meta">{tx('引用方案', 'Linked profiles')} · {refs.length}</div>
                <Tooltip title={hint}>{refs.slice(0, 3).join(' · ') || '—'}{refs.length > 3 && ` … +${refs.length - 3}`}</Tooltip>
              </div>
              <div className="sc-row-actions">
                <Button size="small" icon={<ReloadOutlined />} onClick={() => setAction({ kind: 'refresh', remote })}>{tx('刷新', 'Refresh')}</Button>
                <Button size="small" icon={<ClockCircleOutlined />} onClick={() => setAction({ kind: 'schedule', remote })}>{tx('定时', 'Schedule')}</Button>
                <Button size="small" icon={<HistoryOutlined />} onClick={() => setAction({ kind: 'history', remote })}>{tx('历史', 'History')}</Button>
                <Button size="small" icon={<EditOutlined />} onClick={() => setAction({ kind: 'save', remote })}>{tx('编辑', 'Edit')}</Button>
                <Tooltip title={hint}><Button size="small" danger disabled={!!refs.length} icon={<DeleteOutlined />}
                  onClick={() => setAction({ kind: 'delete', remote })}>{tx('删除', 'Delete')}</Button></Tooltip>
              </div>
            </div>;
          })}
          <Pagination align="end" hideOnSinglePage showSizeChanger={false} pageSize={pageSize} current={current}
            total={items.length} onChange={setPage} />
        </div>}
      {action && <RemoteModal action={action} refs={action.remote ? references(action.remote.id) : []} onClose={() => setAction(undefined)} />}
    </div>
  );
}
