import {uiText} from '../i18n';
import type {ActionDef, ConditionMetric, ViewDef} from '../types';
import type {ReactNode} from 'react';
import {cx, tx} from '../lib/format';
import {Callout} from './Callout';
import {Icon} from './Icon';
import {Overview} from './Overview';
import {Pager} from './Pager';
import {RowList} from './RowList';

function emptyCopy(q: string, category: string): {title: string; description: string} {
    if (q && category) {
        return {
            title: uiText("没有同时匹配的条目"),
            description: `${uiText("当前分类里没有匹配「")}${q}${uiText("」的条目，换一个关键词或切回「全部」试试。")}`,
        };
    }
    if (q) {
        return {
            title: uiText("没有找到匹配的条目"),
            description: `${uiText("没有匹配「")}${q}${uiText("」的条目，可以换一个关键词重新搜索。")}`,
        };
    }
    if (category) {
        return {
            title: uiText("这个分类下没有条目"),
            description: uiText("切回「全部」可以查看当前编辑分类的其他内容。"),
        };
    }
    return {
        title: uiText("这个分类暂时没有可显示的条目"),
        description: uiText("可能当前存档槽不包含这部分数据。可以切换其他分类继续查看。"),
    };
}

function ViewSkeleton() {
    return (
        <div className="view-skeleton" role="status" aria-label={uiText("正在加载")}>
            <div className="skeleton skeleton-title"/>
            {[0, 1, 2, 3, 4].map((item) => (
                <div className="skeleton-row" key={item}>
                    <div className="skeleton skeleton-line short"/>
                    <div className="skeleton skeleton-line"/>
                    <div className="skeleton skeleton-pill"/>
                </div>
            ))}
            <span className="sr-only">{uiText("正在加载分类视图…")}</span>
        </div>
    );
}

function StatePanel({
    icon,
    title,
    description,
    tone = 'neutral',
    children,
}: {
    icon: 'inbox' | 'search' | 'alert';
    title: string;
    description?: string;
    tone?: 'neutral' | 'danger';
    children?: ReactNode;
}) {
    return (
        <div className={cx('state-panel', tone === 'danger' && 'is-danger')}>
            <span className="state-icon" aria-hidden="true">
                <Icon name={icon} size={26}/>
            </span>
            <h2>{title}</h2>
            {description && <p>{description}</p>}
            {children && <div className="state-actions">{children}</div>}
        </div>
    );
}

/** The scrollable result area below the filters. */
export function ViewContent({
    view,
    sectionId,
    loading,
    error,
    q,
    category,
    offset,
    onAction,
    onApplyMetric,
    onResetFilters,
    onRetry,
    onPage,
}: {
    view: ViewDef | null;
    sectionId: string;
    loading: boolean;
    error: string;
    q: string;
    category: string;
    offset: number;
    onAction: (action: ActionDef, title: string, subtitle?: string) => void;
    onApplyMetric: (metric: ConditionMetric, value: number) => Promise<boolean>;
    onResetFilters: () => void;
    onRetry: () => void;
    onPage: (nextOffset: number) => void;
}) {
    if (loading && !view) return <ViewSkeleton/>;

    if (!view) {
        return (
            <StatePanel
                icon="alert"
                tone="danger"
                title={uiText("这个分类暂时打不开")}
                description={error || uiText('读取当前分类时出现了问题，请重新加载。')}
            >
                <button type="button" className="btn primary" onClick={onRetry}>
                    <Icon name="refresh" size={15}/>
                    {uiText("重新加载")}</button>
            </StatePanel>
        );
    }

    const rows = view.rows || [];
    const total = view.total ?? rows.length;
    const shownOffset = view.offset ?? offset;
    const limit = view.limit ?? 40;
    const filtersActive = Boolean(q || category);
    const empty = emptyCopy(q, category);
    const note = tx(view.note);

    return (
        <div className={cx('view-content', loading && 'is-refreshing')} aria-busy={loading || undefined}>
            {note && (
                <Callout tone="info" icon="info" className="view-note">
                    {note}
                </Callout>
            )}

            {rows.length === 0 ? (
                <StatePanel
                    icon={q ? 'search' : 'inbox'}
                    title={empty.title}
                    description={empty.description}
                >
                    {filtersActive && (
                        <button type="button" className="btn soft" onClick={onResetFilters}>
                            <Icon name="filter" size={15}/>
                            {uiText("清除筛选条件")}</button>
                    )}
                </StatePanel>
            ) : (
                <>
                    {sectionId === 'home' && !filtersActive ? (
                        <Overview rows={rows} onAction={onAction} onApplyMetric={onApplyMetric}/>
                    ) : (
                        <RowList rows={rows} onAction={onAction} onApplyMetric={onApplyMetric}/>
                    )}
                    <Pager
                        offset={shownOffset}
                        limit={limit}
                        total={total}
                        shown={rows.length}
                        loading={loading}
                        onPage={onPage}
                    />
                </>
            )}
        </div>
    );
}
