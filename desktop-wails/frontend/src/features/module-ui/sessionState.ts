import {uiText} from '../../i18n';
// Stop actions are available from the library, the workspace and the editor.
// Keep the same draft protection even when a form has been collapsed.
export const formSessions = new Map<string, {dirty: boolean; saving: boolean; save?: () => Promise<void>}>();

import {confirmAction,showNotice} from '../../lib/desktopDialogs';

export async function allowModuleExit() {
    const sessions = [...formSessions.values()];
    if (sessions.some((state) => state.saving)) {
        void showNotice({title:uiText("模块正在保存"),message:uiText("请等待表单保存完成，再退出客户端。"),key:'exit-while-saving'});
        return false;
    }
    if (!sessions.some(state=>state.dirty)) return true;
    const allowed=await confirmAction({title:uiText("退出并放弃修改？"),message:uiText("模块表单还有未保存的修改。退出后，这些修改将丢失。"),confirmText:uiText("放弃并退出"),tone:'danger',key:'exit-unsaved-modules'});
    return allowed && ![...formSessions.values()].some(state=>state.saving);
}

export async function allowModuleStop(id: string) {
    const sessions=()=>[...formSessions].filter(([key])=>key.startsWith(id+':')).map(([,state])=>state);
    if (sessions().some(state=>state.saving)) throw new Error(uiText("正在保存表单，请稍后再停止模块。"));
    if (!sessions().some(state=>state.dirty)) return true;
    const allowed=await confirmAction({title:uiText("停止模块并放弃修改？"),message:uiText("此模块还有未保存的表单修改。停止后，这些修改将丢失。"),confirmText:uiText("放弃并停止"),tone:'danger',key:'stop-module:'+id});
    if (sessions().some(state=>state.saving)) throw new Error(uiText("正在保存表单，请稍后再停止模块。"));
    return allowed;
}
