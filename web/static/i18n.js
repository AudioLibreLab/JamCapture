// The language of the pages. The texts are written in English in the pages and
// the scripts; lang-<code>.js gives them in another language. The server puts
// the language, chosen in Settings or the one of the computer, in <html lang>.
// A text without translation stays in English.
window.JCText = (function () {
    'use strict';

    // Asked at each text: the dictionaries are loaded after this script.
    function dictionary() {
        const root = typeof document === 'undefined' ? null : document.documentElement;
        return (window.JCLang || {})[root && root.lang] || { texts: {}, messages: {} };
    }

    const has = (o, key) => Object.prototype.hasOwnProperty.call(o, key);
    const oneLine = text => text.trim().replace(/\s+/g, ' ');
    const put = (text, values) => text.replace(/\{(\w+)\}/g, (all, k) => (values && has(values, k) ? values[k] : all));

    // The text in the language of the page; {name} is replaced by values.name.
    function text(english, values) {
        const { texts } = dictionary();
        return put(has(texts, english) ? texts[english] : english, values);
    }

    const patterns = new Map(); // "no recording named {name}" -> { re, names }
    function pattern(english) {
        if (!patterns.has(english)) {
            const names = [];
            const source = english.split(/\{(\w+)\}/).map((part, i) => {
                if (i % 2) {
                    names.push(part);
                    return '([\\s\\S]+?)';
                }
                return part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
            }).join('');
            patterns.set(english, { re: new RegExp('^' + source + '$'), names });
        }
        return patterns.get(english);
    }

    // What the server says, in English. {why} is itself a message.
    text.message = function (english) {
        const { messages } = dictionary();
        if (!english || has(messages, english)) {
            return english ? messages[english] : english;
        }
        for (const known of Object.keys(messages)) {
            const { re, names } = pattern(known);
            const found = names.length ? re.exec(english) : null;
            if (found) {
                const values = {};
                names.forEach((name, i) => { values[name] = name === 'why' ? text.message(found[i + 1]) : found[i + 1]; });
                return put(messages[known], values);
            }
        }
        return english;
    };

    // Translates the page itself, before its scripts fill it. An element with
    // data-t is one text with its tags: a sentence with a word in bold.
    text.page = function () {
        const { texts } = dictionary();
        const known = english => (has(texts, oneLine(english)) ? texts[oneLine(english)] : null);
        document.title = known(document.title) || document.title;
        (function walk(el) {
            ['title', 'aria-label', 'placeholder'].forEach(name => {
                const translated = el.hasAttribute(name) && known(el.getAttribute(name));
                if (translated) {
                    el.setAttribute(name, translated);
                }
            });
            if (el.hasAttribute('data-t')) {
                el.innerHTML = known(el.innerHTML) || el.innerHTML;
                return;
            }
            el.childNodes.forEach(node => {
                if (node.nodeType === 1 && node.tagName !== 'SCRIPT') {
                    walk(node);
                } else if (node.nodeType === 3) {
                    const translated = known(node.data);
                    if (translated) {
                        node.data = node.data.replace(/\S[\s\S]*\S|\S/, () => translated);
                    }
                }
            });
        })(document.body);
    };

    return text;
})();
