import {uiText} from '../../../i18n';
import {Icon} from '../../../components/Icon';

const steps = [
    {number: '01', get title() { return uiText("开发独立编辑器"); }, get detail() { return uiText("任意语言，声明作者与入口"); }},
    {number: '02', get title() { return uiText("打包并上传"); }, get detail() { return uiText("上传 ZIP，提供 HTTPS 直链"); }},
    {number: '03', get title() { return uiText("提交审核上架"); }, get detail() { return uiText("附上测试说明，通过后即可下载"); }},
];

export function LibraryContributorBanner({onOpenDocs}: {onOpenDocs: () => void}) {
    return (
        <section className="lib-banner">
            <div className="lib-banner-copy">
                <h2>{uiText("发布存档编辑器")}</h2>
                <p>{uiText("使用你熟悉的语言开发，在 GitHub 或其他平台托管安装包，审核上架后供用户下载。")}</p>
            </div>
            <ol className="lib-banner-steps">
                {steps.map((step) => (
                    <li key={step.number}>
                        <b>{step.number}</b>
                        <span>
                            <strong>{step.title}</strong>
                            <small>{step.detail}</small>
                        </span>
                    </li>
                ))}
            </ol>
            <button
                type="button"
                className="lib-banner-link"
                onClick={onOpenDocs}
            >
                {uiText("阅读模块开发指南")}<Icon name="arrow-right" size={14}/>
            </button>
        </section>
    );
}
