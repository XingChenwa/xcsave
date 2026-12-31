function escapeRegExp(value: string): string {
    return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export function SearchHighlight({text, tokens}: {text: string; tokens: string[]}) {
    if (!text || tokens.length === 0) return <>{text}</>;
    const pattern = new RegExp(`(${tokens.map(escapeRegExp).join('|')})`, 'gi');
    const lowerTokens = new Set(tokens.map((token) => token.toLowerCase()));
    return (
        <>
            {text.split(pattern).map((part, index) => (
                lowerTokens.has(part.toLowerCase())
                    ? <mark key={index}>{part}</mark>
                    : <span key={index}>{part}</span>
            ))}
        </>
    );
}
