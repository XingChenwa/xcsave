import {uiText} from '../i18n';
import type {ViewDef} from '../types';
import {tx} from '../lib/format';
import {Icon} from './Icon';

/** Sticky utility bar above the list: search, category chips, count and refresh. */
export function FilterBar({
    view,
    q,
    qInput,
    category,
    loading,
    onQInputChange,
    onSearch,
    onClearSearch,
    onPickCategory,
    onRefresh,
}: {
    view: ViewDef;
    q: string;
    qInput: string;
    category: string;
    loading: boolean;
    onQInputChange: (value: string) => void;
    onSearch: () => void;
    onClearSearch: () => void;
    onPickCategory: (value: string) => void;
    onRefresh: () => void;
}) {
    const categories = view.categories || [];
    const total = view.total ?? (view.rows || []).length;
    const hasSearch = Boolean(view.search);
    const hasFilter = Boolean(q || category);

    return (
        <div className="filter-bar">
            {hasSearch && (
                <form
                    className="search-field"
                    role="search"
                    onSubmit={(event) => {
                        event.preventDefault();
                        onSearch();
                    }}
                >
                    <span className="search-icon" aria-hidden="true">
                        <Icon name="search" size={16}/>
                    </span>
                    <input
                        type="search"
                        className="search-input"
                        aria-label={uiText("搜索当前分类")}
                        placeholder={uiText("搜索当前分类（回车确认）")}
                        value={qInput}
                        onChange={(event) => onQInputChange(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === 'Escape' && (qInput || q)) {
                                event.preventDefault();
                                onClearSearch();
                            }
                        }}
                    />
                    {(qInput || q) && (
                        <button
                            type="button"
                            className="field-clear"
                            onClick={onClearSearch}
                            aria-label={uiText("清除搜索")}
                            title={uiText("清除搜索")}
                        >
                            <Icon name="x" size={14}/>
                        </button>
                    )}
                </form>
            )}

            {categories.length > 0 && (
                <div className="chip-row" role="group" aria-label={uiText("按分类筛选")}>
                    <button
                        type="button"
                        className={`chip ${category === '' ? 'is-active' : ''}`}
                        aria-pressed={category === ''}
                        onClick={() => onPickCategory('')}
                    >
                        {uiText("全部")}</button>
                    {categories.map((item) => (
                        <button
                            type="button"
                            key={item.value}
                            className={`chip ${category === item.value ? 'is-active' : ''}`}
                            aria-pressed={category === item.value}
                            title={item.value}
                            onClick={() => onPickCategory(item.value)}
                        >
                            {tx(item.label, item.value)}
                        </button>
                    ))}
                </div>
            )}

            <div className="filter-meta">
                {loading && <span className="spinner" aria-label={uiText("正在刷新")}/>}
                <span className="result-count" aria-live="polite">
                    {hasFilter ? uiText("筛选出 ") : uiText("共 ")}
                    <strong>{total}</strong> {uiText("项")}</span>
                <button
                    type="button"
                    className={`btn ghost icon-only sm refresh-btn ${loading ? 'is-spinning' : ''}`}
                    onClick={onRefresh}
                    disabled={loading}
                    aria-label={uiText("重新加载当前分类")}
                    title={uiText("重新加载当前分类")}
                >
                    <Icon name="refresh" size={16}/>
                </button>
            </div>
        </div>
    );
}
