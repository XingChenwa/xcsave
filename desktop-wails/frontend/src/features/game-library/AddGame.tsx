import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import {backend} from '../../api';
import {useEffect, useRef, useState} from 'react';
import {Icon} from '../../components/Icon';
import {editionKey, type GameRef} from './games';
import type {GameLibrary} from './useGameLibrary';

export function AddGame({
    library,
    onAdd,
    onClose,
    platforms,
}: {
    library: GameLibrary;
    onAdd: (item: GameRef) => void;
    onClose: () => void;
    platforms: string[];
}) {
    const ref = useRef<HTMLDialogElement>(null);
    const [name, setName] = useState('');
    const [id, setID] = useState('');
    const [platform, setPlatform] = useState('ps5');
    useEffect(() => {
        ref.current?.showModal();
    }, []);
    const [offlineName, match] = useState('');
    useEffect(() => {
        match('');
        if (platform !== 'ps5' || !/^(PPSA|CUSA)[0-9]{5}$/.test(id)) return;
        let stale = false;
        backend
            .libraryTitles([id])
            .then((rows) => {
                if (!stale) match(rows?.[0]?.name || '');
            })
            .catch(() => {});
        return () => {
            stale = true;
        };
    }, [platform, id]);
    const profile = library.profiles.find(
        (p) => editionKey(p.platform, p.titleId) === editionKey(platform, id),
    );
    const picks = library.profiles
        .filter(
            (p) =>
                p.platform === platform &&
                [p.name, p.titleId, p.alias]
                    .join(' ')
                    .toLowerCase()
                    .includes((name || id).toLowerCase()),
        )
        .slice(0, 5);
    return (
        <dialog ref={ref} className="gl-dialog" onCancel={onClose} aria-label={uiText("添加游戏")}>
            <form
                onSubmit={(event) => {
                    event.preventDefault();
                    if ((name.trim() || offlineName) && id.trim())
                        onAdd({platform, titleId: id.trim().toUpperCase(), name: name.trim() || offlineName});
                }}
            >
                <div className="gl-heading">
                    <h2>{uiText("添加游戏")}</h2>
                    <button className="btn ghost" type="button" aria-label={uiText("关闭")} onClick={onClose}>
                        <Icon name="x" />
                    </button>
                </div>
                <label>
                    {uiText("平台")}<Select className="form-input" label={uiText("平台")} value={platform}
                        onChange={next => { setPlatform(next); setID(''); }}
                        options={platforms.map(p => ({value: p, label: p.toUpperCase()}))}/>
                </label>
                <label>
                    {uiText("游戏名称")}<input
                        className="form-input"
                        autoFocus
                        required={!offlineName}
                        maxLength={100}
                        placeholder={uiText("手动输入或搜索游戏目录")}
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                    />
                </label>
                {picks.length > 0 && !profile && (
                    <div className="gl-suggest">
                        {picks.map((p) => (
                            <button
                                key={p.titleId}
                                type="button"
                                onClick={() => {
                                    setID(p.titleId);
                                    setName(p.name);
                                }}
                            >
                                {p.name}{' '}
                                <small>
                                    {p.titleId} {p.region}
                                </small>
                            </button>
                        ))}
                    </div>
                )}
                <label>
                    {uiText("游戏 ID")}<input
                        className="form-input"
                        required
                        maxLength={64}
                        pattern={
                            platform === 'ps5' ? '[A-Za-z]{4}[0-9]{5}' : '[a-zA-Z0-9][a-zA-Z0-9._\\-]{0,63}'
                        }
                        value={id}
                        onChange={(e) => setID(e.target.value.toUpperCase())}
                        placeholder={platform === 'ps5' ? uiText("如 PPSA00000") : uiText("与模块的 titleIds 一致")}
                    />
                </label>
                <p>
                    {profile || offlineName
                        ? uiText("已匹配目录中的「") + (profile?.name || offlineName) + '」'
                        : uiText("同一平台、相同 ID 的存档和编辑器会自动归到一起。")}
                </p>
                <button
                    className="btn primary"
                    disabled={(!name.trim() && !offlineName) || !id.trim()}
                    type="submit"
                >
                    {uiText("加入游戏库")}</button>
            </form>
        </dialog>
    );
}
