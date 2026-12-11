# RM-P0-2 merge stack verification

Integration of PRs #45-#60 into `master` in order, one at a time.
Each row is verified in a clean detached worktree at the resulting `origin/master`.

| PR | merge sha | tree sha | build | vet | test | failure |
| -- | --------- | -------- | ----- | --- | ---- | ------- |
| 45 | d21837a20b939ee2f89c3417693f36266333bbd8 | 8bd488090a05fe78774891d46516106547eb4045 | 0 | 0 | 0 | - |
| 46 | 76348b869ad5195f443020fba29e6e5e19970422 | 98e39a228f1e8c5c83ab8bafc53c28f7651184c6 | 0 | 0 | 0 | - |
| 47 | 95bde1e8ad87d8fcd4ced199c0da9d049a4e690f | 0de14db5ec2a3942611895963da50a9a165b0817 | 0 | 0 | 0 | - |
| 48 | f10c505813cadd336c05da65983229480309f504 | d65ee1afb5d1070c889d965af80e198f07729d1b | 0 | 0 | 0 | - |
| 49 | 8f4be076e2cfe28e05550502c31904312e502314 | 29fe92cdb28485800985dbeb39808f970805a829 | 0 | 0 | 0 | - |
| 50 | 732d7115b9d493aece683ba379c9b8f3b7938618 | 6727a7069fff05162968390ba8af8811549696d0 | 0 | 0 | 0 | - |
| 51 | bb6c34ce9f3a73dd1372de1f99315194bbf77318 | 7812eebc8b80266640ed093b3d0f1e90ca57da8b | 0 | 0 | 0 | - |
| 52 | 6d4b2c40279161033d8e73ac590f0413046bb00b | c1b78309d55de07ece453c3ff176e4a8a14c319c | 0 | 0 | 0 | - |
| 53 | e10607e75e2cb47bc91bc9ccb90be06b9bbc77d6 | b368f9b12328c42827f8f633958830411c139f86 | 0 | 0 | 0 | - |
| 54 | c7ff98446443aac46415049a1e27246e247d9ee2 | bf1d95f4c5cadba502e3d75155a5369cea28f641 | 0 | 0 | 0 | - |
| 55 | 71d5b8ee056ad33224dbb4d05a23192b7099d543 | 551b16bf27937d1f5a35768cbc6083424053500b | 0 | 0 | 0 | - |
| 56 | 0cf8c0ab2a3dc0f7fdde9bad54fae4bc5dc7b86e | 212e15e416ae9ccd40766ad8a75e9a0097f6f427 | 0 | 0 | 0 | - |
| 57 | 6850ca719c5622fe4dfc5eb74960f30ad8dbce13 | 6002b767b46e8286fdf41d0d14c3f751c088533b | 0 | 0 | 0 | - |
| 58 | 1d109560f43e918873d1db9ef004a3ad74e8211f | 84d108823b8c9529b13d474c01b9485f927f19b8 | 0 | 0 | 0 | - |
| 59 | 2b7d6ecc58026f4c5c16d9943927bfbf7f99550e | 695bbd433f133caf8ad31602559a535fb1e6cd9f | 0 | 0 | 0 | - |
| 60 | 1bcb9723e3ca6b692ee1fd35a31028ab39fe4953 | 6bb345a0cc99be4aecab9a12380af33391d17482 | 0 | 0 | 0 | - |

Final `origin/master`: `1bcb9723e3ca6b692ee1fd35a31028ab39fe4953` (all 16 merges verified).
