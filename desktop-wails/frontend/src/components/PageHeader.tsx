import type {ReactNode} from 'react';

export function PageHeader({
    title,
    description,
    meta,
    actions,
}: {
    title: string;
    description?: ReactNode;
    meta?: ReactNode;
    actions?: ReactNode;
}) {
    return (
        <header className="studio-page-head">
            <div className="studio-page-head-copy">
                <h1 className="studio-page-title">{title}</h1>
                {description && <p className="studio-page-sub">{description}</p>}
            </div>
            {(meta || actions) && (
                <div className="studio-page-head-side">
                    {meta}
                    {actions && <div className="studio-page-actions">{actions}</div>}
                </div>
            )}
        </header>
    );
}
