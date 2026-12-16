| Command | Mean Wall Time [ms] | Factor |
|:---|---:|---:|
| `diskus ~` | 182.5 ± 3.3 | 1.00 |
| `pdu ~` | 193.8 ± 2.9 | 1.06 |
| `gdu -npc ~` | 236.3 ± 12.7 | 1.29 |
| `GOMAXPROCS=100 gdu -npc ~` | 301.6 ± 20.5 | 1.65 |
| `dust -d0 ~` | 364.0 ± 8.9 | 1.99 |
| `dua ~` | 440.2 ± 13.4 | 2.41 |
| `gdu -npc --db=tmp.badger ~` | 723.3 ± 12.6 | 3.96 |
| `du -hs ~` | 736.3 ± 2.4 | 4.03 |
| `duc index ~` | 834.9 ± 3.5 | 4.57 |
| `ncdu -0 -o /dev/null ~` | 1347.0 ± 4.2 | 7.38 |
| `gdu -npc --db=tmp.db ~` | 1681.5 ± 11.5 | 9.21 |
