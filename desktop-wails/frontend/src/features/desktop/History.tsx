import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import {useEffect, useState} from 'react';
import {backend} from '../../api';
import type {PS5Backup} from '../../types';
import {cleanError} from '../../lib/format';
import {Panel} from './Tools';
import {trackTask} from './tasks';
type Row = NonNullable<Awaited<ReturnType<typeof backend.saveVersions>>>[number];
export function History({
    backup,
    close,
    refresh,
}: {
    backup: PS5Backup;
    close: () => void;
    refresh: () => void;
}) {
    const [id, setId] = useState(''),
        [rows, setRows] = useState<Row[]>([]),
        [selected, select] = useState(''),
        [base, compare] = useState(''),
        [busy, setBusy] = useState(true),
        [error, setError] = useState(''),
        [copy, setCopy] = useState(''),
        [confirm, ask] = useState('');
    const row = rows.find((v) => v.id === selected) || rows[0],
        prev = rows.find((v) => v.id === base) || rows[rows.indexOf(row) + 1];
    const files = Object.keys({...prev?.files, ...row?.files}).filter(
        (n) => row?.files?.[n] !== prev?.files?.[n],
    );
    useEffect(() => {
        let live = true;
        void (async () => {
            try {
                const m = await backend.ps5RawWorkspace(backup.workspacePath || backup.downloadDir);
                if (!live) return;
                setId(m.id);
                const list = await backend.saveVersions(m.id, false);
                if (live) setRows(list || []);
            } catch (e) {
                if (live) setError(cleanError(e));
            } finally {
                if (live) setBusy(false);
            }
        })();
        return () => {
            live = false;
        };
    }, [backup]);
    function choose(key: string) {
        select(key);
        compare('');
        ask('');
        setCopy('');
        setError('');
    }
    async function act(action: string, form?: FormData) {
        if (busy) return;
        setBusy(true);
        setError('');
        ask('');
        try {
            if (action === 'restore') {
                setCopy(await trackTask(uiText("恢复存档副本"), () => backend.restoreSaveVersion(id, row.id)));
                refresh();
            } else if (action === 'new') {
                setRows((await trackTask(uiText("创建存档快照"), () => backend.saveVersions(id, true))) || []);
                choose('');
            } else {
                const list = await backend.updateSaveVersion(
                    id,
                    row.id,
                    String(form?.get('name') || ''),
                    String(form?.get('note') || ''),
                    String(form?.get('tags') || ''),
                    !!form?.has('locked'),
                    action === 'delete',
                );
                setRows(list || []);
                if (action === 'delete') choose('');
                else setCopy('');
            }
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy(false);
        }
    }
    return (
        <Panel
            wide
            title={uiText("版本历史")}
            sub={backup.titleName + ' · ' + backup.titleId + ' · ' + backup.timestamp}
            close={close}
            busy={busy}
        >
            <div className="xc-split">
                <aside>
                    <button
                        className="btn primary"
                        disabled={busy || !rows.length}
                        onClick={() => void act('new')}
                    >
                        {uiText("＋ 创建快照")}</button>
                    {rows.map((v, i) => (
                        <button
                            className="xc-entry"
                            key={v.id}
                            disabled={busy}
                            aria-pressed={v === row}
                            onClick={() => choose(v.id)}
                        >
                            <strong>{v.name || v.action}</strong>
                            <small>
                                {new Date(v.time).toLocaleString()} {v.locked ? uiText(" · 已锁定") : ''}
                            </small>
                            {v.tags && <small>{v.tags}</small>}
                            {i === 0 && <em>{uiText("最新记录")}</em>}
                        </button>
                    ))}
                </aside>
                <main>
                    {busy && <p role="status">{uiText("正在处理存档，请稍候…")}</p>}
                    {error && <p role="alert">{error}</p>}
                    {row && (
                        <>
                            <form
                                key={row.id + row.name + row.note + row.tags + row.locked}
                                onSubmit={(e) => {
                                    e.preventDefault();
                                    void act('edit', new FormData(e.currentTarget));
                                }}
                            >
                                <h3>{row.action}</h3>
                                <div className="xc-line">
                                    <input
                                        name="name"
                                        aria-label={uiText("名称")}
                                        defaultValue={row.name}
                                        maxLength={50}
                                        placeholder={uiText("给这份存档起个名字")}
                                    />
                                    <input
                                        name="tags"
                                        aria-label={uiText("标签")}
                                        defaultValue={row.tags}
                                        maxLength={90}
                                        placeholder={uiText("标签，用逗号分隔")}
                                    />
                                </div>
                                <textarea
                                    name="note"
                                    aria-label={uiText("备注")}
                                    rows={2}
                                    defaultValue={row.note}
                                    maxLength={400}
                                    placeholder={uiText("备注")}
                                />
                                <div className="xc-line">
                                    <label>
                                        <input
                                            type="checkbox"
                                            name="locked"
                                            defaultChecked={row.locked}
                                            disabled={row === rows[rows.length - 1]}
                                        />{' '}
                                        {uiText("锁定保护")}</label>
                                    <button className="btn sm" disabled={busy}>
                                        {uiText("保存资料")}</button>
                                </div>
                            </form>
                            {rows.length > 1 && (
                                <>
                                    <h3>{uiText("文件对比")}</h3>
                                    <Select key={row.id} label={uiText("比较版本")} value={prev?.id || ''} onChange={compare}
                                        options={[
                                            ...(!prev ? [{value: '', label: uiText("选择另一份快照")}] : []),
                                            ...rows.filter(v => v !== row).map(v => ({
                                                value: v.id, label: v.name || v.action, detail: new Date(v.time).toLocaleString(),
                                            })),
                                        ]}/>
                                    {prev && (
                                        <div className="xc-box">
                                            {!files.length
                                                ? uiText("文件内容相同")
                                                : files.map((n) => (
                                                      <div key={n}>
                                                          {!row.files?.[n]
                                                              ? uiText("移除")
                                                              : !prev.files?.[n]
                                                                ? uiText("新增")
                                                                : uiText("修改")}
                                                          　<code>{n}</code>
                                                      </div>
                                                  ))}
                                        </div>
                                    )}
                                </>
                            )}
                            {!!row.fields?.length && (
                                <details>
                                    <summary>{uiText("本次保存的字段变化 ·")} {row.fields.length}</summary>
                                    {row.fields.map((v, i) => (
                                        <p key={i}>{v}</p>
                                    ))}
                                </details>
                            )}
                            <p>{uiText("恢复会在存档库生成独立副本，保留当前文件。")} {!backup.localOnly && '传回 PS5 需要再次确认。'}</p>
                            {confirm ? (
                                <div className="xc-line">
                                    <button className="btn" onClick={() => ask('')}>
                                        {uiText("取消")}</button>
                                    <button
                                        className="btn primary"
                                        disabled={busy}
                                        onClick={() => void act(confirm)}
                                    >
                                        {confirm === 'restore' ? uiText("确认恢复为新副本") : uiText("确认永久删除快照")}
                                    </button>
                                </div>
                            ) : (
                                <div className="xc-line">
                                    <button
                                        className="btn primary"
                                        disabled={busy}
                                        onClick={() => ask('restore')}
                                    >
                                        {uiText("恢复为新副本")}</button>
                                    <button
                                        className="btn"
                                        disabled={busy || row.locked}
                                        onClick={() => ask('delete')}
                                    >
                                        {uiText("删除快照")}</button>
                                </div>
                            )}
                            {copy && (
                                <div className="xc-box" role="status">
                                    {uiText("副本已生成")}<br />
                                    <code>{copy}</code>
                                </div>
                            )}
                        </>
                    )}
                </main>
            </div>
        </Panel>
    );
}
