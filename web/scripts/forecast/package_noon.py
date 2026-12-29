"""Validate raw votes before generating the public summary and offline kit."""
from pathlib import Path
import sys,zipfile,json
from grade_noon import evaluate
from noon_models import DATA,MODELS
src=Path(__file__).resolve().parent
web=src.parents[1]
folder=Path(sys.argv[1])
report=evaluate(folder,DATA)
summary={name:{k:v for k,v in part.items() if k!='days'} for name,part in report.items()}
(web/'app/research/noon/scores.json').write_text(json.dumps(summary,indent=2)+'\n')
with zipfile.ZipFile(web/'public/research/flow/noon-results.zip','w',zipfile.ZIP_DEFLATED) as kit:
    for f in ['noon_models.py','grade_noon.py','noon-guide.md']:
        kit.write(src/f, 'README.md' if f.endswith('.md') else f)
    kit.write(DATA,'montreal.csv')
    kit.writestr('scores.json',json.dumps(report,indent=2)+'\n')
    for sub in ['','review']:
        for model in MODELS+['prompts']:
            file=folder/sub/(model+'.json')
            kit.write(file,Path('recordings')/sub/file.name)
for name,part in summary.items():
    print(name,{key:(v['hits'],v['answered']) for key,v in part['scores'].items()})
    print({k:v for k,v in part.items() if k!='scores'})
