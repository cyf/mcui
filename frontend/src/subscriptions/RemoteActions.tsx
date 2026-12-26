import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Checkbox, Empty, Form, Input, InputNumber, Modal, Pagination, Radio, Skeleton, Switch, Tag, message } from 'antd';
import { apiRequest } from '../api';
import { useI18n, type TxFn } from '../i18n';
import type { Remote } from './model';

export const path = '/api/subscriptions/remotes';
export const queryKey = ['subscription-remotes'];
export type Action = { kind: 'save'; remote?: Remote } | { kind: 'refresh' | 'delete' | 'history' | 'schedule'; remote: Remote };
interface Snapshot { id: number; count: number; capturedAt: number }
interface Diff {
  token: string; before: number; after: number; added: number; modified: number; removed: number;
  skipped: number; retained: number; guarded: boolean; reordered: boolean;
  changes: { kind: 'added' | 'modified' | 'removed' | 'retained'; name: string; protocol: string; format: string }[];
}

export function resultLabel(remote: Remote, tx: TxFn) {
  const labels: Record<string, string> = {
    success: tx('成功', 'Success'), rollback: tx('已回滚', 'Restored'),
    partial: tx(`跳过 ${remote.skipped}，保留 ${remote.retained}`, `Skipped ${remote.skipped}, retained ${remote.retained}`),
    storage_failed: tx('快照读写失败', 'Snapshot storage error'),
    fetch_failed: tx('拉取失败', 'Fetch failed'), invalid: tx('无可用数据', 'Invalid data'),
    limit: tx('超过大小或数量限制', 'Limit exceeded'), guarded: tx('节点骤减，待手动确认', 'Large drop, review required'),
  };
  return labels[remote.lastResult] ?? '—';
}

function Changes({ diff }: { diff: Diff }) {
  const { tx } = useI18n();
  const [page, setPage] = useState(1);
  const labels = { added: tx('新增', 'Added'), modified: tx('修改', 'Changed'), removed: tx('移除', 'Removed'), retained: tx('保留', 'Retained') };
  const colors = { added: 'green', modified: 'orange', removed: 'red', retained: 'blue' };
  return <div className="sub-rows">
    <strong>{tx('节点数量', 'Nodes')}：{diff.before} → {diff.after}</strong>
    <div>{(Object.keys(labels) as (keyof typeof labels)[]).map(k => <Tag key={k} color={colors[k]}>{labels[k]} {diff[k]}</Tag>)}</div>
    {diff.skipped > 0 && <Alert type="warning" showIcon title={tx(`有 ${diff.skipped} 项无法识别，已在末尾保留 ${diff.retained} 个未匹配的旧节点。`,
      `${diff.skipped} entries could not be parsed. Kept ${diff.retained} unmatched previous nodes at the end.`)} />}
    {diff.reordered && <div>{tx('节点顺序有变化', 'Node order changed')}</div>}
    {!diff.changes.length && !diff.reordered && <div className="sub-meta">{tx('节点内容未变', 'No node changes')}</div>}
    {diff.changes.slice((page - 1) * 8, page * 8).map((change, i) => <div key={i} style={{ overflowWrap: 'anywhere' }}>
      <Tag color={colors[change.kind]}>{labels[change.kind]}</Tag>{change.name} · {change.protocol} · {change.format}
    </div>)}
    <Pagination size="small" current={page} onChange={setPage} pageSize={8} total={diff.changes.length} hideOnSinglePage showSizeChanger={false} />
    <div className="sub-meta">{tx('预览有效期 5 分钟；应用时不会再次拉取。', 'Valid for five minutes. Applying does not fetch again.')}</div>
  </div>;
}

export function RemoteModal({ action, refs, onClose, onCreate }: {
  action: Action; refs: string[]; onClose: () => void; onCreate?: (id: number) => void;
}) {
  const { tx } = useI18n();
  const cache = useQueryClient();
  const { kind, remote } = action;
  const [name, setName] = useState(remote?.name ?? '');
  const [url, setUrl] = useState('');
  const [enabled, setEnabled] = useState(!!remote?.refreshMinutes);
  const [minutes, setMinutes] = useState(remote?.refreshMinutes || 360);
  const [notify, setNotify] = useState(!!remote?.notifyFailures);
  const [snapshotId, setSnapshotId] = useState<number>();
  const [acceptDrop, setAcceptDrop] = useState(false);
  const endpoint = remote ? `${path}/${remote.id}` : path;
  const blocked = kind === 'delete' && refs.length > 0;
  const history = useQuery({ queryKey: ['remote-history', remote?.id], enabled: kind === 'history', gcTime: 0,
    queryFn: ({ signal }) => apiRequest<Snapshot[]>(`${endpoint}/history`, { signal }) });
  const input = { name: name.trim(), url: url.trim() };
  const preview = useMutation({ gcTime: 0, mutationFn: () => apiRequest<Diff>(`${endpoint}/preview`, {
    method: 'POST', body: JSON.stringify(kind === 'save' ? input : {}),
  }) });
  const diff = preview.data;
  const needsPreview = !!remote && (kind === 'save' || kind === 'refresh') && !diff;
  const save = useMutation({
    gcTime: 0,
    mutationFn: async () => {
      if (!remote) return apiRequest<Remote>(endpoint, { method: 'POST', body: JSON.stringify(input) });
      if (kind === 'delete') await apiRequest(endpoint, { method: 'DELETE' });
      else if (kind === 'schedule') await apiRequest(`${endpoint}/schedule`, { method: 'PUT', body: JSON.stringify({ refreshMinutes: enabled ? minutes : 0, notifyFailures: notify }) });
      else if (kind === 'history') await apiRequest(`${endpoint}/restore`, { method: 'POST', body: JSON.stringify({ snapshotId, updatedAt: remote.updatedAt }) });
      else if (diff) await apiRequest(`${endpoint}/apply`, { method: 'POST', body: JSON.stringify({ token: diff.token, acceptDrop }) });
    },
    onSuccess: async saved => {
      await Promise.all([cache.invalidateQueries({ queryKey }), cache.invalidateQueries({ queryKey: ['subscription-preview'] })]);
      message.success(kind === 'delete' ? tx('已删除', 'Deleted') : kind === 'history' ? tx('已回滚并暂停自动刷新', 'Restored and paused automatic refresh') : tx('已保存', 'Saved'));
      if (saved) onCreate?.(saved.id);
      onClose();
    },
  });
  const titles = { save: remote ? tx('编辑远程订阅', 'Edit remote subscription') : tx('新建远程订阅', 'New remote subscription'),
    refresh: tx('刷新远程订阅', 'Refresh remote subscription'), delete: tx('删除远程订阅？', 'Delete remote subscription?'),
    schedule: tx('定时刷新', 'Scheduled refresh'), history: tx('历史快照', 'Snapshot history') };
  const ok = needsPreview ? tx('拉取并预览', 'Fetch preview') : diff ? tx('确认应用', 'Apply changes') : kind === 'delete' ? tx('删除', 'Delete')
    : kind === 'history' ? tx('回滚并暂停刷新', 'Restore and pause') : kind === 'schedule' ? tx('保存', 'Save') : tx('保存并拉取', 'Save and fetch');
  const disabled = blocked || (kind === 'save' && (!name.trim() || (!remote && !url.trim()))) || (kind === 'history' && !history.data?.some(s => s.id === snapshotId))
    || (kind === 'schedule' && enabled && (minutes < 15 || minutes > 10080)) || (!!diff?.guarded && !acceptDrop);
  const error = preview.error ?? save.error;
  const pending = save.isPending || preview.isPending;
  return <Modal open className="sub-modal" title={titles[kind]} okText={ok} cancelText={tx('取消', 'Cancel')}
    okButtonProps={{ danger: kind === 'delete' || kind === 'history' || diff?.guarded, disabled }} confirmLoading={pending}
    onCancel={() => { if (!pending) onClose(); }} onOk={() => { if (needsPreview) preview.mutate(); else save.mutate(); }}>
    <div className="sub-rows">
      {remote && <strong>{remote.name} · #{remote.id}</strong>}
      {kind === 'save' && !diff && <Form layout="vertical" component="div" disabled={pending}>
        <Form.Item label={tx('名称', 'Name')} htmlFor="sc-remote-name" required>
          <Input id="sc-remote-name" maxLength={64} value={name} onChange={e => setName(e.target.value)} />
        </Form.Item>
        <Form.Item label={tx('订阅地址', 'Subscription URL')} htmlFor="sc-remote-url" required={!remote}
          extra={tx('仅限公网 HTTPS，不允许重定向。上限为 2 MiB、2000 个节点。', 'Public HTTPS only. No redirects. Limits: 2 MiB and 2,000 nodes.')}>
          <Input.Password id="sc-remote-url" autoComplete="new-password" visibilityToggle={false} value={url}
            placeholder={remote ? tx('地址不回显，留空保留原地址', 'Saved URL hidden. Leave blank to keep it.') : 'https://…'} onChange={e => setUrl(e.target.value)} />
        </Form.Item>
      </Form>}
      {kind === 'save' && !!remote && !!url.trim() && <Alert type="warning" showIcon title={tx('更换订阅地址会清空旧地址的历史快照。', 'Changing the source URL clears its history.')} />}
      {kind === 'delete' && <p>{tx('将永久删除此远程订阅及全部快照。', 'Permanently delete the feed and all its snapshots.')}</p>}
      {kind === 'refresh' && !diff && <p>{tx('先拉取变更供核对。确认前不会替换当前快照。', 'Review the changes before replacing the current snapshot.')}</p>}
      {kind === 'schedule' && <>
        <div className="mcui-switch-tile">
          <span className="mcui-switch-tile-label">{tx('启用定时自动刷新', 'Automatic refresh')}</span>
          <Switch checked={enabled} onChange={setEnabled} disabled={pending} />
        </div>
        {enabled && <>
          <div className="mcui-inline-row" style={{ justifyContent: 'space-between' }}>
            <span>{tx('刷新间隔（15–10080 分钟）', 'Interval (15–10080 min)')}</span>
            <InputNumber min={15} max={10080} precision={0} disabled={pending} style={{ width: 150 }}
              value={minutes || null} onChange={v => setMinutes(v ?? 0)} />
          </div>
          <Checkbox checked={notify} disabled={pending} onChange={e => setNotify(e.target.checked)}>
            {tx('连续失败 3 次时通过已配置的渠道通知一次', 'Notify once via configured channels after three consecutive failures')}
          </Checkbox>
          <div className="sub-meta">{tx('部分成功时保留未匹配项。节点数下降一半或更多时停止本次更新，需手动预览确认。',
            'Partial results retain unmatched nodes. A drop of 50% or more requires manual review.')}</div>
        </>}
      </>}
      {kind === 'history' && (history.isError ? <Alert type="error" title={history.error.message} action={<Button onClick={() => history.refetch()}>{tx('重试', 'Retry')}</Button>} />
        : history.isPending ? <Skeleton active /> : !history.data.length ? <Empty description={tx('暂无历史快照', 'No previous snapshots')} /> : <>
          <Radio.Group value={snapshotId} onChange={e => setSnapshotId(e.target.value)} disabled={pending}>
            {history.data.map(s => <div key={s.id}><Radio value={s.id}>#{s.id} · {new Date(s.capturedAt).toLocaleString()} · {tx(`${s.count} 个节点`, `${s.count} nodes`)}</Radio></div>)}
          </Radio.Group>
          <Alert type="warning" showIcon title={tx('将恢复旧凭据并暂停定时刷新。当前快照会保留在历史中。', 'Restores older credentials and pauses the schedule. The current snapshot is saved to history.')} />
        </>)}
      {diff && <>
        <Changes diff={diff} />
        {diff.guarded && <Checkbox checked={acceptDrop} disabled={pending} onChange={e => setAcceptDrop(e.target.checked)}>
          {tx('我已核实节点数下降至少一半，仍要应用', 'I reviewed the drop of at least 50% and want to apply it')}</Checkbox>}
        <Button disabled={pending} onClick={() => { setAcceptDrop(false); preview.reset(); save.reset(); }}>{tx('返回并重新预览', 'Back to preview setup')}</Button>
      </>}
      {!!refs.length && <Alert showIcon type="warning" title={blocked ? tx('请先移除以下方案中的引用', 'Unlink these profiles first')
        : tx('受影响的订阅方案', 'Affected profiles')} description={refs.join(' · ')} />}
      {error && <Alert type="error" showIcon title={/https?:\/\//i.test(error.message) ? tx('操作失败，请检查订阅地址后重试。', 'Check the URL and try again.') : error.message} />}
    </div>
  </Modal>;
}
