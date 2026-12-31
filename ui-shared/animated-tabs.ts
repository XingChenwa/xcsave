/** Shared enhancement for React/Vue tab bars. Selection and keyboard behavior
 * remain owned by the app; this only measures a non-interactive indicator. */
export const tabBars = '.xc-tabs:not(.xc-tree),.gl-segments,.gl-tabs,.lib-segments,.ws-tabs,.workflow-view-switch,.library-selection-tabs,.module-detail-tabs,.module-workspace-tabs,.segmented,.mode-tabs,.design-tabs,.guide-tabs,.legal-tabs,.platform-picker,.chip-picker';
const activeTab = '[aria-selected="true"],[aria-pressed="true"],[aria-current="page"],.is-active,.active';

export function installAnimatedTabs(root: HTMLElement = document.body) {
    const groups = new Map<HTMLElement, HTMLElement[]>();
    let frame = 0;
    let stopped = false;
    const schedule = () => {
        if (!stopped && !frame) frame = requestAnimationFrame(update);
    };
    const sizes = new ResizeObserver(schedule);
    function update() {
        frame = 0;
        if (stopped) return;
        for (const [group, buttons] of groups) {
            if (!root.contains(group)) {
                sizes.unobserve(group);
                buttons.forEach(button => sizes.unobserve(button));
                groups.delete(group);
            }
        }
        for (const group of root.querySelectorAll<HTMLElement>(tabBars)) {
            const buttons = Array.from(group.children).filter((item): item is HTMLElement =>
                item instanceof HTMLElement && item.matches('button,a,[role="tab"]'));
            const previous = groups.get(group);
            if (!previous || previous.length !== buttons.length || previous.some((button, i) => button !== buttons[i])) {
                previous?.forEach(button => sizes.unobserve(button));
                groups.set(group, buttons);
                sizes.observe(group);
                buttons.forEach(button => sizes.observe(button));
            }
            const selected = buttons.find(button => button.matches(activeTab));
            if (!selected || !selected.getClientRects().length || !group.clientWidth) {
                group.removeAttribute('data-tab-motion');
                continue;
            }
            const parent = group.getBoundingClientRect();
            const child = selected.getBoundingClientRect();
            // Use layout pixels, including scroll and border offsets. Transforms
            // applied to a theme/container must not magnify the indicator twice.
            const scaleX = parent.width / group.offsetWidth || 1;
            const scaleY = parent.height / group.offsetHeight || 1;
            const x = (child.left - parent.left) / scaleX + group.scrollLeft - group.clientLeft;
            const y = (child.top - parent.top) / scaleY + group.scrollTop - group.clientTop;
            const width = child.width / scaleX;
            const height = child.height / scaleY;
            const radius = getComputedStyle(selected).borderRadius;
            group.style.setProperty('--tab-height', `${height}px`);
            group.style.setProperty('--tab-radius', radius === '0px' ? '8px' : radius);
            group.style.setProperty('--tab-x', `${x}px`);
            group.style.setProperty('--tab-y', `${y}px`);
            group.style.setProperty('--tab-width', `${width}px`);
            if (getComputedStyle(group).position === 'static') group.classList.add('tab-motion-relative');
            if (!group.hasAttribute('data-tab-motion')) {
                group.setAttribute('data-tab-motion', '');
                // First paint has no travel from an arbitrary starting point.
                requestAnimationFrame(() => { if (!stopped && root.contains(group)) group.dataset.tabMotion = 'ready'; });
            }
        }
    }
    const changes = new MutationObserver(schedule);
    changes.observe(root, {subtree:true, childList:true, attributes:true,
        attributeFilter:['class','aria-selected','aria-pressed','aria-current','hidden','dir']});
    root.addEventListener('scroll', schedule, true);
    window.addEventListener('resize', schedule);
    document.fonts?.addEventListener('loadingdone', schedule);
    schedule();
    return () => {
        stopped = true;
        cancelAnimationFrame(frame);
        changes.disconnect();
        sizes.disconnect();
        root.removeEventListener('scroll', schedule, true);
        window.removeEventListener('resize', schedule);
        document.fonts?.removeEventListener('loadingdone', schedule);
        for (const group of groups.keys()) {
            group.removeAttribute('data-tab-motion');
            group.classList.remove('tab-motion-relative');
            for (const variable of ['--tab-x','--tab-y','--tab-width','--tab-height','--tab-radius']) group.style.removeProperty(variable);
        }
        groups.clear();
    };
}
