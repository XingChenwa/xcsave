import type {RowDef} from '../types';
import {RowCard, rowHasArt, type MetricHandler, type RowActionHandler} from './RowCard';

/**
 * A gallery for visual rows (vehicles, weapons) plus a regular card list for
 * everything else. With only one visual row the layout stays a simple list.
 */
export function RowList({rows, onAction, onApplyMetric}: {
    rows: RowDef[];
    onAction: RowActionHandler;
    onApplyMetric: MetricHandler;
}) {
    const gallery = rows.filter(rowHasArt);
    const useGallery = gallery.length >= 2;
    const listRows = useGallery ? rows.filter((row) => !rowHasArt(row)) : rows;

    return (
        <>
            {useGallery && (
                <div className="media-grid">
                    {gallery.map((row, index) => (
                        <RowCard
                            key={index}
                            row={row}
                            variant="media"
                            onAction={onAction}
                            onApplyMetric={onApplyMetric}
                        />
                    ))}
                </div>
            )}
            {listRows.length > 0 && (
                <div className="row-list">
                    {listRows.map((row, index) => (
                        <RowCard
                            key={index}
                            row={row}
                            onAction={onAction}
                            onApplyMetric={onApplyMetric}
                        />
                    ))}
                </div>
            )}
        </>
    );
}
