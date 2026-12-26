import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Checkbox, Empty, Form, Input, Modal, Pagination, Select, Skeleton, Switch, Tag, message } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined, SearchOutlined } from '@ant-design/icons';
import { apiRequest } from '../api';
import { formatProtocolLabel } from '../cores';
import { useI18n } from '../i18n';
import type { External, Profile } from './model';

const path = '/api/subscriptions/externals';
const queryKey = ['subscription-externals'];
const pageSize = 12;
type Operation = { action: 'enable' | 'disable' | 'delete'; ids: number[] };
type ImportResult = { created: number; duplicates: number };

function ExternalEditor({ node, refs, onClose, onSaved }: {
  node?: External; refs: string[]; onClose: () => void; onSaved: () => Promise<void>;
}) {
  const { tx } = useI18n();
  const [text, setText] = useState('');
  const [name, setName] = useState(node?.name ?? '');
  const [region, setRegion] = useState(node?.region ?? '');
  const [tags, setTags] = useState(node?.tags ?? []);
  const [note, setNote] = useState(node?.note ?? '');
  const [enabled, setEnabled] = useState(node?.enabled ?? true);
  const save = useMutation({
    gcTime: 0,
    mutationFn: () => apiRequest<ImportResult | undefined>(node ? `${path}/${node.id}` : path, {
      method: node ? 'PUT' : 'POST', body: JSON.stringify({ name, text, region, tags, note, enabled }),
    }),
    onSuccess: async result => {
      setText('');
      message.success(result ? tx(`已导入 ${result.created} 个，跳过重复 ${result.duplicates} 个`, `Imported ${result.created}, skipped ${result.duplicates} duplicates`)
        : tx('外部节点已更新', 'External node updated'));
      await onSaved();
      onClose();
    },
  });
  const invalidRegion = !!region && !/^[A-Z]{2}$/.test(region);
  return <Modal open className="sub-modal" width={600} title={node ? tx('编辑外部节点', 'Edit external node') : tx('添加外部节点', 'Add external nodes')}
    okText={node ? tx('保存', 'Save') : tx('导入', 'Import')} cancelText={tx('取消', 'Cancel')} confirmLoading={save.isPending}
    okButtonProps={{ disabled: invalidRegion || !(node ? name : text).trim() }} onOk={() => save.mutate()}
    onCancel={() => { if (!save.isPending) onClose(); }}>
    {!!refs.length && <Alert type="warning" showIcon title={tx('修改会影响以下方案：', 'Changes affect these profiles: ') + refs.join(' · ')} />}
    <Form layout="vertical" disabled={save.isPending}>
      <Form.Item label={node ? tx('替换节点（留空保留原凭据）', 'Replace node (blank keeps credentials)') : tx('分享链接、Base64 或 Clash YAML', 'Share links, Base64 or Clash YAML')}
        required={!node} htmlFor="external-text" extra={node ? tx('仅接受一个节点。', 'Enter one node only.')
          : tx('每行一条链接，或粘贴含 proxies 的配置。每次最多 500 个；无法识别的条目会阻止整批导入。重复项保留原设置。',
            'One link per line, or paste a config with proxies. Up to 500 nodes. Invalid entries block the batch. Duplicates keep existing settings.')}>
        <Input.TextArea id="external-text" value={text} rows={node ? 3 : 5} autoComplete="off" spellCheck={false} onChange={e => setText(e.target.value)} />
      </Form.Item>
      <div className="mcui-form-grid-2">
        <Form.Item label={node ? tx('名称', 'Name') : tx('自定义名称（仅单条）', 'Custom name (single only)')} required={!!node} htmlFor="external-name">
          <Input id="external-name" value={name} maxLength={512} onChange={e => setName(e.target.value)} />
        </Form.Item>
        <Form.Item label={tx('地区', 'Region')} htmlFor="external-region" validateStatus={invalidRegion ? 'error' : undefined}
          help={invalidRegion ? tx('请输入两位地区代码', 'Use a two-letter region code') : undefined}>
          <Input id="external-region" placeholder="JP" value={region} maxLength={2} onChange={e => setRegion(e.target.value.toUpperCase())} />
        </Form.Item>
      </div>
      <Form.Item label={tx('标签', 'Tags')} htmlFor="external-tags">
        <Select id="external-tags" mode="tags" maxCount={16} tokenSeparators={[',', '，']} value={tags} onChange={setTags} />
      </Form.Item>
      <Form.Item label={tx('内部备注', 'Internal note')} htmlFor="external-note">
        <Input id="external-note" value={note} maxLength={256} onChange={e => setNote(e.target.value)} />
      </Form.Item>
      <Form.Item label={tx('启用', 'Enabled')} htmlFor="external-enabled">
        <Switch id="external-enabled" checked={enabled} onChange={setEnabled} />
      </Form.Item>
    </Form>
    {save.error && <Alert type="error" showIcon title={save.error.message} />}
  </Modal>;
}

export default function Externals() {
  const { tx } = useI18n();
  const cache = useQueryClient();
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [ids, setIds] = useState<number[]>([]);
  const [editing, setEditing] = useState<External | 'new'>();
  const [operation, setOperation] = useState<Operation>();
  const nodes = useQuery({ queryKey, queryFn: ({ signal }) => apiRequest<External[]>(path, { signal }) });
  const profiles = useQuery({ queryKey: ['subscription-profiles'],
    queryFn: ({ signal }) => apiRequest<Profile[]>('/api/subscriptions/profiles', { signal }) });
  const refresh = async () => {
    setIds([]);
    await Promise.all([cache.invalidateQueries({ queryKey }), cache.invalidateQueries({ queryKey: ['subscription-preview'] })]);
  };
  const batch = useMutation({
    mutationFn: (op: Operation) => apiRequest(`${path}/batch`, { method: 'POST', body: JSON.stringify(op) }),
    onSuccess: async () => {
      message.success(tx('操作成功', 'Changes saved'));
      await refresh();
      setOperation(undefined);
    },
  });
  const loadError = (nodes.isError || profiles.isError) && <Alert type="error" showIcon title={tx('无法加载外部节点或引用', 'Failed to load nodes or references')}
    description={(nodes.error ?? profiles.error)?.message} action={<Button onClick={() => { nodes.refetch(); profiles.refetch(); }}>{tx('重试', 'Retry')}</Button>} />;
  if (!nodes.data || !profiles.data) return loadError || <Skeleton active />;
  const refs = new Map<number, string[]>();
  for (const p of profiles.data) {
    for (const id of p.externalIds ?? []) {
      if (!refs.has(id)) refs.set(id, []);
      refs.get(id)!.push(`${p.name} #${p.id}`);
    }
  }
  const q = keyword.trim().toLowerCase();
  const matches = nodes.data.filter(n => [`#${n.id}`, n.name, n.region, n.protocol, n.format, n.note, ...(n.tags ?? [])].join(' ').toLowerCase().includes(q));
  const current = Math.min(page, Math.ceil(matches.length / pageSize) || 1);
  const visible = matches.slice((current - 1) * pageSize, current * pageSize);
  const selected = new Set(ids);
  const checked = visible.filter(n => selected.has(n.id)).length;
  const start = (action: Operation['action'], targets = ids) => { batch.reset(); setOperation({ action, ids: targets }); };
  const actions = { enable: tx('启用', 'Enable'), disable: tx('停用', 'Disable'), delete: tx('删除', 'Delete') };
  const affected = [...new Set(operation?.ids.flatMap(id => refs.get(id) ?? []) ?? [])];
  const blocked = operation?.action === 'delete' && !!affected.length;
  const placeholder = tx('搜索名称、地区、标签、协议或备注', 'Search name, region, tags, protocol or note');
  return <div className="sc-catalog">
    {loadError}
    <div className="mcui-page-header">
      <div className="mcui-page-header-meta">{tx('仅导入可信且允许分发的节点。链接用于通用订阅，Clash 节点用于 Mihomo，不跨格式转换。',
        'Import only trusted nodes you can redistribute. Links supply raw feeds and Clash nodes supply Mihomo. No cross-format conversion.')}</div>
      <div className="mcui-filter-bar">
        <Input allowClear aria-label={placeholder} placeholder={placeholder} prefix={<SearchOutlined />} value={keyword}
          onChange={e => { setKeyword(e.target.value); setIds([]); setPage(1); }} />
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setEditing('new')}>{tx('添加 / 导入', 'Add / import')}</Button>
      </div>
    </div>
    {!matches.length ? <Empty description={q ? tx('没有匹配项', 'No matches') : tx('暂无外部节点', 'No external nodes yet')} /> : <>
      <div className="sub-actions">
        <Checkbox checked={checked === visible.length} indeterminate={checked > 0 && checked < visible.length}
          onChange={e => {
            for (const n of visible) e.target.checked ? selected.add(n.id) : selected.delete(n.id);
            setIds([...selected]);
          }}>{tx('本页', 'This page')}</Checkbox>
        <span className="sub-meta">{tx(`已选 ${ids.length} / ${matches.length}`, `Selected ${ids.length} / ${matches.length}`)}</span>
        {!!ids.length && <Button size="small" type="text" className="mcui-subtle-btn" onClick={() => setIds([])}>{tx('清空', 'Clear')}</Button>}
        {(['enable', 'disable', 'delete'] as const).map(action => <Button key={action} size="small" danger={action === 'delete'}
          disabled={!ids.length || ids.length > 500} onClick={() => start(action)}>{actions[action]}</Button>)}
        {ids.length > 500 && <span>{tx('每次最多 500 项', 'Limit: 500 per batch')}</span>}
      </div>
      <div>{visible.map(n => {
        const used = refs.get(n.id) ?? [];
        return <div className="sc-entry" key={n.id}>
          <div>
            <div className="mcui-inline-row">
              <Checkbox checked={selected.has(n.id)} onChange={e => setIds(e.target.checked ? [...ids, n.id] : ids.filter(id => id !== n.id))}>
                <strong>{n.name}</strong> · #{n.id}
              </Checkbox>
              <Tag color={n.enabled ? 'success' : 'default'} style={{ marginInlineEnd: 0 }}>
                {n.enabled ? actions.enable : actions.disable}
              </Tag>
            </div>
            <div className="sub-meta" style={{ marginTop: 2 }}>{[n.region, formatProtocolLabel(n.protocol), n.format === 'clash' ? 'Clash' : 'URI'].filter(Boolean).join(' · ')}</div>
          </div>
          <div>
            <div className="mcui-inline-row">
              {n.tags?.map(tag => <Tag key={tag} style={{ marginInlineEnd: 0 }}>{tag}</Tag>)}
              {n.note && <span>{n.note}</span>}
            </div>
            <div className="sub-meta" style={{ marginTop: 2 }}>{used.length ? tx('引用：', 'Used by: ') + used.join(' · ') : tx('未引用', 'Unused')}</div>
          </div>
          <div className="sc-row-actions">
            <Button size="small" icon={<EditOutlined />} onClick={() => setEditing(n)}>{tx('编辑', 'Edit')}</Button>
            <Button size="small" onClick={() => start(n.enabled ? 'disable' : 'enable', [n.id])}>{n.enabled ? actions.disable : actions.enable}</Button>
            <Button size="small" danger disabled={!!used.length} icon={<DeleteOutlined />} onClick={() => start('delete', [n.id])}>{actions.delete}</Button>
          </div>
        </div>;
      })}</div>
      <Pagination align="end" hideOnSinglePage showSizeChanger={false} pageSize={pageSize} current={current} total={matches.length} onChange={setPage} />
    </>}
    {editing && <ExternalEditor node={editing === 'new' ? undefined : editing} refs={editing === 'new' ? [] : refs.get(editing.id) ?? []}
      onClose={() => setEditing(undefined)} onSaved={refresh} />}
    {operation && <Modal open className="sub-modal" title={tx(`${actions[operation.action]} ${operation.ids.length} 个外部节点？`, `${actions[operation.action]} ${operation.ids.length} external nodes?`)}
      okText={actions[operation.action]} cancelText={tx('取消', 'Cancel')} okButtonProps={{ danger: operation.action === 'delete', disabled: blocked }}
      confirmLoading={batch.isPending} onOk={() => batch.mutate(operation)} onCancel={() => { if (!batch.isPending) setOperation(undefined); }}>
      <p>{nodes.data.filter(n => operation.ids.includes(n.id)).map(n => `${n.name} #${n.id}`).join(' · ')}</p>
      {!!affected.length && <Alert showIcon type="warning" title={blocked ? tx('请先从这些方案移除节点', 'Remove nodes from these profiles first')
        : tx('将影响这些方案', 'Affected profiles')} description={affected.join(' · ')} />}
      {batch.error && <Alert showIcon type="error" title={batch.error.message} />}
    </Modal>}
  </div>;
}
