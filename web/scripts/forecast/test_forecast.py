import unittest
from forecast import HERE, DEC, H, examples, read, score, validate, json


class TestForecast(unittest.TestCase):
    def test_split_and_scores(self):
        train, test = examples(read(HERE/'er-hourly.csv'))
        self.assertFalse({r[0] for r in train} & {r[0] for r in test})
        self.assertTrue(all(r[1]+4*H < DEC for r in train))
        self.assertTrue(all(r[1]>=DEC for r in test))
        result = score(train,test)
        self.assertEqual(result['rows'],6089)
        self.assertAlmostEqual(result['mae']['fixed'],3.3006968038112827)
        self.assertEqual(result['vsBlend']['wins'],22)
        self.assertEqual(result['vsRecent']['wins'],13)
        self.assertEqual(result['times'], list(range(7,20)))

    def test_targets_do_not_change_features(self):
        site='held'
        series={DEC+i*H:10 for i in range(-168,5)}
        before=examples({site:series})[1][0]
        series[DEC+4*H]=500
        after=examples({site:series})[1][0]
        self.assertEqual(before[:-1],after[:-1])
        self.assertNotEqual(before[-1],after[-1])
        del series[DEC+4*H]
        self.assertFalse(examples({site:series})[1])

    def test_candidates(self):
        for x in [[0]*23,[True]*24,[1.1]*24,[-1]*24,[float('nan')]*24,{}]:
            with self.assertRaises(ValueError):
                validate(x)
