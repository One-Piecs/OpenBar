import unittest
from longbridge_parity import compare, instant

class ParityTest(unittest.TestCase):
    def setUp(self):
        self.start = instant("2026-12-09T16:04:00Z")
        self.cli = [{"time":"2026-12-09T11:04:00-05:00","open":"13.535","high":"13.566","low":"13.530","close":"13.565","volume":"26200"}]
        self.hub = {"fresh":True,"source":"upstream","symbol":"MUU.US","period":"1m","session":"intraday","adjust":"none","candles":[{"time":self.start,"session":"Intraday","open":13.535,"high":13.566,"low":13.530,"close":13.565,"volume":26200}]}
    def run_compare(self, session="intraday"):
        return compare(self.cli,self.hub,"MUU.US","1m",session,"none",self.start,self.start+120)
    def test_match(self):
        self.assertTrue(self.run_compare()["match"])
    def test_field_and_missing(self):
        self.hub["candles"][0]["close"]=13.54
        self.cli.append(dict(self.cli[0],time="2026-12-09T16:05:00Z"))
        result=self.run_compare()
        self.assertFalse(result["match"])
        self.assertEqual(result["differences"][0]["fields"]["close"]["hub"],"13.54")
        self.assertEqual(result["differences"][1]["missing"],"hub")
    def test_entire_side_missing(self):
        self.hub["candles"]=[]
        self.assertEqual(self.run_compare()["differences"][0]["missing"],"hub")
    def test_no_fresh_or_duplicate(self):
        self.hub["fresh"]=False
        with self.assertRaises(ValueError): self.run_compare()
        self.hub["fresh"]=True
        self.cli.append(dict(self.cli[0]))
        with self.assertRaises(ValueError): self.run_compare()
    def test_eth_requires_session(self):
        self.hub["session"]="all"
        with self.assertRaises(ValueError): self.run_compare("all")
        self.cli[0]["session"]="Intraday"
        self.assertTrue(self.run_compare("all"))
    def test_contract_mismatch(self):
        self.hub["adjust"]="forward"
        with self.assertRaises(ValueError): self.run_compare()

if __name__=="__main__":
    unittest.main()
