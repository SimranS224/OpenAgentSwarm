"""Rebuild the public download from the pinned archive."""
import json
import zipfile
from forecast import HERE, REV, read, examples, score
from urllib.request import urlretrieve

csv = HERE/'er-hourly.csv'
if not csv.exists():
    urlretrieve('https://raw.githubusercontent.com/Arephan/quebec-er-wait-times/'+REV+'/data/er-hourly.csv', csv)
result = score(*examples(read(csv)))
web = HERE.parents[1]
report = json.dumps(result,indent=2)+'\n'
(web/'app/research/discovery/scores.json').write_text(report)
with zipfile.ZipFile(web/'public/research/flow/quebec.zip','w',zipfile.ZIP_DEFLATED) as kit:
    for name in ('forecast.py','test_forecast.py','README.md','er-hourly.csv'):
        kit.write(HERE/name,name)
    kit.writestr('weights.json',json.dumps([result['fixed']]*24))
    kit.writestr('scores.json',report)
