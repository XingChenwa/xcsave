import {uiText} from '../i18n';
import {Icon} from './Icon';

export function Pager({
    offset,
    limit,
    total,
    shown,
    loading,
    onPage,
}: {
    offset: number;
    limit: number;
    total: number;
    shown: number;
    loading: boolean;
    onPage: (nextOffset: number) => void;
}) {
    if (shown <= 0) return null;
    const hasPrev = offset > 0;
    const hasNext = offset + shown < total;
    if (!hasPrev && !hasNext) return null;
    return (
        <nav className="pager" aria-label={uiText("分页")}>
            <span className="pager-summary">
                {uiText("第")} {offset + 1}–{offset + shown} {uiText("项，共")} {total} {uiText("项")}</span>
            <div className="pager-actions">
                <button
                    type="button"
                    className="btn ghost sm"
                    disabled={!hasPrev || loading}
                    onClick={() => onPage(Math.max(0, offset - limit))}
                >
                    <Icon name="chevron-left" size={15}/>
                    {uiText("上一页")}</button>
                <span className="pager-page">{(Math.floor(offset / Math.max(1, limit)) + 1)}</span>
                <button
                    type="button"
                    className="btn ghost sm"
                    disabled={!hasNext || loading}
                    onClick={() => onPage(offset + limit)}
                >
                    {uiText("下一页")}<Icon name="chevron-right" size={15}/>
                </button>
            </div>
        </nav>
    );
}
