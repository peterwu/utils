
vim9script
const reset = "\e[0m"

def Style(id: number): string
    var codes: list<string> = []
    const mode = &termguicolors ? 'gui' : 'cterm'
    for [key, code] in items({bold: '1', italic: '3', underline: '4',
                              reverse: '7', strikethrough: '9'})
        if synIDattr(id, key, mode) == '1'
            add(codes, code)
        endif
    endfor
    for [key, code] in items({fg: '38', bg: '48'})
        const rgb = synIDattr(id, key .. '#', 'gui')
        const index = synIDattr(id, key, 'cterm')
        if &termguicolors && rgb =~ '^#\x\{6}$'
            const values = mapnew([1, 3, 5],
                (_, i) => str2nr(rgb[i : i + 1], 16))
            add(codes, code .. ';2;' .. join(values, ';'))
        elseif index =~ '^\d\+$'
            add(codes, code .. ';5;' .. index)
        endif
    endfor
    return empty(codes) ? '' : "\e[" .. join(codes, ';') .. 'm'
enddef

def Render(target: string)
    var styles = {0: ''}
    var lines: list<string> = []
    const cr = &fileformat == 'dos' ? "\r" : ''
    for n in range(1, line('$'))
        const text = getline(n)
        var start = 0
        var current = ''
        var output = ''
        for i in range(strlen(text))
            const id = synIDtrans(synID(n, i + 1, 1))
            if !has_key(styles, id)
                styles[id] = Style(id)
            endif
            if styles[id] != current
                output ..= strpart(text, start, i - start)
                if current != ''
                    output ..= reset
                endif
                current = styles[id]
                output ..= current
                start = i
            endif
        endfor
        output ..= strpart(text, start) .. (current == '' ? '' : reset)
        add(lines, output .. (n < line('$') || &endofline ? cr : ''))
    endfor
    writefile(lines, target, &endofline ? '' : 'b')
enddef

set nomodeline noswapfile noundofile
if !exists('g:syntax_on')
    syntax enable
endif
for job in json_decode(readfile($VIMCAT_LIST)[0])
    try
        set nomodeline
        execute 'edit! ' .. fnameescape(job[0])
        if !empty(&syntax) && !&binary
            Render(job[1])
        endif
    catch
        # Leave this operand to GNU cat if highlighting fails.
    endtry
endfor
noautocmd qall!
