Each cell is one run on ALAN. The number in brackets is how often the program asked. "unknown" needs a person.

**hold**

| First request | Earlier cases | any class |
| --- | --- | --- |
| never left the host | 04 | unknown |
| lost on the way | - | unknown |
| arrives after the program has moved on | 14 | unknown |
| booked | 05, 06, 08, 09, 10, 13, 19, 20 | unknown |
| booked, result does not fit | 12 | unknown |
| declined for good | 11 | unknown |
| still being worked on, declined later | - | unknown |
| still being worked on, booked later | - | unknown |
| booked, provider cannot be asked | 17 | unknown |
| booked, asked a day later | - | unknown |
| booked, provider restored from a backup | - | unknown |

**hopeful**

| First request | Earlier cases | 1 nothing | 2 read, not final | 3 read, may lag | 4 receipts | 5 final no, by itself | 6 fence on request | 7 keys kept for ever | 8 keys kept for a time | 9 a person looks |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| never left the host | 04 | done | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) |
| lost on the way | - | done | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) |
| arrives after the program has moved on | 14 | TWO BOOKINGS | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | done (1) | done (1) | done (1) | TWO BOOKINGS (1) |
| booked | 05, 06, 08, 09, 10, 13, 19, 20 | TWO BOOKINGS | done (1) | TWO BOOKINGS (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) |
| booked, result does not fit | 12 | TWO BOOKINGS | done (1) | TWO BOOKINGS (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) |
| declined for good | 11 | done | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) | done (1) |
| still being worked on, declined later | - | done | FALSE: settled as applied (1) | done (1) | done (1) | done (3) | done (3) | done (3) | done (3) | done (1) |
| still being worked on, booked later | - | TWO BOOKINGS | done (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (1) |
| booked, provider cannot be asked | 17 | TWO BOOKINGS | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) | TWO BOOKINGS (3) |
| booked, asked a day later | - | TWO BOOKINGS | done (1) | TWO BOOKINGS (1) | done (1) | done (1) | done (1) | done (1) | TWO BOOKINGS (1) | done (1) |
| booked, provider restored from a backup | - | TWO BOOKINGS | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) |

**rule**

| First request | Earlier cases | 1 nothing | 2 read, not final | 3 read, may lag | 4 receipts | 5 final no, by itself | 6 fence on request | 7 keys kept for ever | 8 keys kept for a time | 9 a person looks |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| never left the host | 04 | unknown | unknown (3) | unknown (3) | unknown (3) | done (2) | done (1) | done (1) | done (1) | unknown (3) |
| lost on the way | - | unknown | unknown (3) | unknown (3) | unknown (3) | done (2) | done (1) | done (1) | done (1) | unknown (3) |
| arrives after the program has moved on | 14 | unknown | unknown (3) | unknown (3) | unknown (3) | done (2) | done (1) | done (1) | done (1) | unknown (3) |
| booked | 05, 06, 08, 09, 10, 13, 19, 20 | unknown | unknown (3) | done (2) | done (1) | done (1) | done (1) | done (1) | done (1) | unknown (3) |
| booked, result does not fit | 12 | unknown | unknown (3) | done (2) | done (1) | done (1) | done (1) | done (1) | done (1) | unknown (3) |
| declined for good | 11 | unknown | unknown (3) | done (2) | unknown (3) | done (1) | done (1) | done (1) | done (1) | unknown (3) |
| still being worked on, declined later | - | unknown | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) |
| still being worked on, booked later | - | unknown | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) |
| booked, provider cannot be asked | 17 | unknown | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) | unknown (3) |
| booked, asked a day later | - | unknown | unknown (3) | done (2) | done (1) | done (1) | done (1) | done (1) | unknown | unknown (3) |
| booked, provider restored from a backup | - | unknown | unknown (3) | unknown (3) | unknown (3) | TWO BOOKINGS (2) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | TWO BOOKINGS (1) | unknown (3) |

**Totals**, over the eleven fates

| Policy | Class | Two bookings | False conclusion | Right conclusion | Workflow done | Left unknown | A person is needed | Questions |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| hold | any | 0 | 0 | 0 | 0 | 11 | 11 | 0 |
| hopeful | 1 nothing | 7 | 7 | 4 | 4 | 0 | 0 | 0 |
| hopeful | 2 read, not final | 3 | 4 | 7 | 7 | 0 | 0 | 13 |
| hopeful | 3 read, may lag | 7 | 7 | 4 | 4 | 0 | 0 | 13 |
| hopeful | 4 receipts | 4 | 4 | 7 | 7 | 0 | 0 | 13 |
| hopeful | 5 final no, by itself | 4 | 4 | 7 | 7 | 0 | 0 | 17 |
| hopeful | 6 fence on request | 3 | 3 | 8 | 8 | 0 | 0 | 17 |
| hopeful | 7 keys kept for ever | 3 | 2 | 9 | 8 | 0 | 0 | 17 |
| hopeful | 8 keys kept for a time | 4 | 2 | 9 | 7 | 0 | 0 | 17 |
| hopeful | 9 a person looks | 4 | 4 | 7 | 7 | 0 | 11 | 13 |
| rule | 1 nothing | 0 | 0 | 0 | 0 | 11 | 11 | 0 |
| rule | 2 read, not final | 0 | 0 | 0 | 0 | 11 | 11 | 33 |
| rule | 3 read, may lag | 0 | 0 | 4 | 4 | 7 | 7 | 29 |
| rule | 4 receipts | 0 | 0 | 3 | 3 | 8 | 8 | 27 |
| rule | 5 final no, by itself | 1 | 1 | 7 | 7 | 3 | 3 | 21 |
| rule | 6 fence on request | 1 | 1 | 7 | 7 | 3 | 3 | 17 |
| rule | 7 keys kept for ever | 1 | 0 | 8 | 7 | 3 | 3 | 17 |
| rule | 8 keys kept for a time | 1 | 0 | 7 | 6 | 4 | 4 | 16 |
| rule | 9 a person looks | 0 | 0 | 0 | 0 | 11 | 11 | 33 |
