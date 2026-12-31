import {uiText} from '../i18n';
import type {ModuleAuthor} from '../types';

export function ModuleAuthors({
    authors,
    language,
}: {
    authors?: ModuleAuthor[];
    language?: string;
}) {
    const names = (authors ?? []).map((author) => author.name).filter(Boolean);
    if (!names.length && !language) return null;
    return (
        <p className="module-authors">
            {names.length ? `${uiText("作者：")}${names.join('、')}` : uiText("作者未声明")}
            {language ? ` · ${language}` : ''}
        </p>
    );
}
