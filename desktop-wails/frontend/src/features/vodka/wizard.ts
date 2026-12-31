import type {VodkaSlot} from './types';

export const importSlot = (file: string) => {
    const leaf = file.split('/').pop() || '';
    return leaf === 'memory.dat' ? 'SARC0015' : leaf;
};

export function matchVodkaSlots(files: string[], saves: VodkaSlot[], provider: string) {
    const counts = new Map<string,number>();
    for (const file of files) {const slot=importSlot(file);counts.set(slot,(counts.get(slot)||0)+1);}
    return files.map(file => {
        const slot=importSlot(file);
        const hits=saves.filter(row=>row.supported&&row.slot===slot&&(!provider||row.provider===provider));
        const issue=counts.get(slot)!>1?'duplicate':hits.length>1?'ambiguous':hits.length===0?'missing':undefined;
        return {file,slot,target:issue?undefined:hits[0],issue};
    });
}
