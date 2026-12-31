import {uiText} from '../i18n';
import type {RowDef} from '../types';
import {tx} from '../lib/format';
import {playerFaceUrl} from '../lib/assets';
import {FaceAvatar} from './FaceAvatar';
import {Icon, type IconName} from './Icon';
import {RowActionButton, type MetricHandler, type RowActionHandler} from './RowCard';
import {RowList} from './RowList';

function factIcon(label: string): IconName {
    if (/版本|version/i.test(label)) return 'layers';
    if (/区块|section/i.test(label)) return 'box';
    if (/角色|character|player/i.test(label)) return 'user';
    if (/时间|date|clock|time/i.test(label)) return 'clock';
    return 'info';
}

/**
 * Home view: turns the engine's fact rows into a stat grid and its editable
 * money accounts into cards, while keeping any unknown rows in the normal list.
 */
export function Overview({rows, onAction, onApplyMetric}: {
    rows: RowDef[];
    onAction: RowActionHandler;
    onApplyMetric: MetricHandler;
}) {
    const accountRows = rows.filter((row) => (row.actions?.length ?? 0) > 0 && Boolean(tx(row.subtitle)));
    const accounts = new Set(accountRows);
    const factRows = rows.filter((row) => !accounts.has(row) && (row.actions?.length ?? 0) === 0);
    const facts = new Set(factRows);
    const extraRows = rows.filter((row) => !accounts.has(row) && !facts.has(row));

    if (factRows.length === 0 && accountRows.length === 0) {
        return <RowList rows={rows} onAction={onAction} onApplyMetric={onApplyMetric}/>;
    }

    return (
        <div className="overview">
            {factRows.length > 0 && (
                <section className="overview-block" aria-label={uiText("存档信息")}>
                    <div className="fact-grid">
                        {factRows.map((row, index) => {
                            const title = tx(row.title, uiText("存档信息"));
                            const value = tx(row.subtitle, '—');
                            const character = row.playerModel?.character;
                            return (
                                <article className="fact-card" key={index}>
                                    {character ? (
                                        <FaceAvatar
                                            name={character}
                                            src={playerFaceUrl(character)}
                                            size="lg"
                                        />
                                    ) : (
                                        <span className="fact-icon" aria-hidden="true">
                                            <Icon name={factIcon(title)} size={20}/>
                                        </span>
                                    )}
                                    <div className="fact-copy">
                                        <span className="fact-label">{title}</span>
                                        <strong className="fact-value" title={value}>{value}</strong>
                                    </div>
                                </article>
                            );
                        })}
                    </div>
                </section>
            )}

            {accountRows.length > 0 && (
                <section className="overview-block" aria-labelledby="overview-accounts-title">
                    <div className="block-heading">
                        <h2 id="overview-accounts-title">{uiText("资产账户")}</h2>
                        <span className="block-meta">{accountRows.length} {uiText("个账户")}</span>
                    </div>
                    <div className="account-grid">
                        {accountRows.map((row, index) => {
                            const title = tx(row.title, uiText("账户"));
                            const subtitle = tx(row.subtitle);
                            return (
                                <article className="account-card" key={index}>
                                    <div className="account-head">
                                        <span className="account-icon" aria-hidden="true">
                                            <Icon name="wallet" size={19}/>
                                        </span>
                                        <h3>{title}</h3>
                                    </div>
                                    <p className="account-value">{subtitle}</p>
                                    {(row.actions || []).length > 0 && (
                                        <div className="account-actions">
                                            {(row.actions || []).map((action, actionIndex) => (
                                                <RowActionButton
                                                    key={actionIndex}
                                                    action={action}
                                                    title={title}
                                                    subtitle={subtitle}
                                                    onAction={onAction}
                                                />
                                            ))}
                                        </div>
                                    )}
                                </article>
                            );
                        })}
                    </div>
                </section>
            )}

            {extraRows.length > 0 && (
                <section className="overview-block" aria-labelledby="overview-extra-title">
                    <div className="block-heading">
                        <h2 id="overview-extra-title">{uiText("其他信息")}</h2>
                    </div>
                    <RowList rows={extraRows} onAction={onAction} onApplyMetric={onApplyMetric}/>
                </section>
            )}
        </div>
    );
}
