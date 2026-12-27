# ST7735 driver

Many displays use the ST7735 chip, and there are several versions (ST7735B, ST7735R and ST7735S). Two displays that look identical can need different settings. Set these fields of `st7735.Device`:

| Problem | Field |
|---|---|
| Black is white, and white is black | `Invert: true` |
| Red is blue, and blue is red | `SwapRedBlue: true` |
| There is noise at the edges | `ColumnOffset` and `RowOffset` |

With the REPL command `lcd` of `examples/st7735`, you can try some settings before you change the program:

| Command | Effect |
|---|---|
| `lcd 0 cmd 21` | Invert the colors |
| `lcd 0 cmd 20` | Do not invert the colors |
| `lcd 0 cmd 36 c8` | Swap red and blue, with rotation 0 |
| `lcd 0 cmd 36 c0` | Do not swap red and blue, with rotation 0 |

If this does not correct the problem, your display can need a different setup sequence.
