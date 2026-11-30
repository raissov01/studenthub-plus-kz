import {test,expect,onboard,fits,label} from './fixtures';
import {config} from './content';
const meta={id:71,title:'Language game',description:'',visibility:'public',questionCount:4,timePerQuestion:30,shuffle:false,isDraft:false};
const questions=Array.from({length:4},(_,i)=>({id:100+i,position:i+1,type:'mcq',prompt:`Question ${i+1}?`,options:['One','Two','Three','Four'],timeLimit:30}));

test('game powers, immediate feedback, sound preferences and final accuracy work without changing grade',async({page,lang})=>{
 const t=(kk:string,ru:string)=>label(lang,kk,ru);let submitted: {answers: {questionId:number;answer:number}[]}|undefined;
 await page.route('**/api/config',r=>r.fulfill({json:{...config,features:{...config.features,quiz:true}}}));
 await page.route('**/api/quiz/**',async r=>{
  const path=new URL(r.request().url()).pathname;
  if(path.endsWith('/play'))return r.fulfill({json:{quiz:meta,questions}});
  const body=r.request().postDataJSON();
  if(path.endsWith('/feedback')){
   if(body.hint)return r.fulfill({json:{eliminated:[0,2]}});
   return r.fulfill({json:{answer:{questionId:body.questionId,position:body.questionId-99,type:'mcq',prompt:`Question ${body.questionId-99}?`,view:{options:questions[0].options},given:body.answer,correct:1,credit:body.answer===1?1:0,isCorrect:body.answer===1,graded:true,explanation:'Explanation',timeSpent:0}}});
  }
  submitted=body;
  return r.fulfill({json:{attemptId:null,quizId:71,quizTitle:meta.title,mode:'practice',percentage:75,correctCount:3,wrongCount:1,maxScore:4,answers:[]}});
 });
 await onboard(page,lang);await page.goto('/quiz/71/game');
 await page.getByRole('button',{name:t('Ойынды бастау','Начать игру'),exact:true}).click();
 await page.getByRole('button',{name:/50\/50/}).click();
 await expect(page.getByRole('radio')).toHaveCount(2);
 await page.getByRole('button',{name:new RegExp(t('Екі есе ұпай','Двойные баллы'))}).click();
 await page.getByRole('button',{name:/\+10/}).click();
 await expect(page.getByRole('button',{name:/\+10/})).toBeDisabled();
 for(let i=0;i<3;i++){
  await page.getByRole('radio',{name:'Two',exact:true}).check();
  await page.getByRole('button',{name:t('Жауап беру','Ответить'),exact:true}).click();
  await expect(page.getByRole('heading',{name:t('Дұрыс!','Верно!'),exact:true})).toBeVisible();
  await page.getByRole('button',{name:t('Келесі сұрақ','Следующий вопрос'),exact:true}).click();
 }
 await page.getByRole('button',{name:new RegExp(t('Серияны сақтау','Защита серии'))}).click();
 await page.getByRole('radio',{name:'One',exact:true}).check();
 await page.getByRole('button',{name:t('Жауап беру','Ответить'),exact:true}).click();
 await expect(page.getByText(t('Серия сақталды!','Серия сохранена!'),{exact:true})).toBeVisible();
 await page.getByRole('button',{name:t('Нәтижені көру','Посмотреть результат'),exact:true}).click();
 await expect(page.getByRole('heading',{name:t('Ойын нәтижесі','Результат игры'),exact:true})).toBeFocused();
 await expect(page.getByText('75%',{exact:true})).toBeVisible();
 expect(submitted?.answers.map(a=>a.answer)).toEqual([1,1,1,0]);
 expect(submitted?.answers).toHaveLength(4);
 const sound=page.getByRole('button',{name:new RegExp(t('Дыбыс:','Звук:'))});
 await sound.click();await expect(sound).toHaveAttribute('aria-pressed','false');
 expect(await page.evaluate(()=>localStorage.getItem('studenthub.quiz.sound'))).toBe('false');
 await fits(page);
});

test('guest capability quiz is playable without signing in',async({page,lang})=>{
 const t=(kk:string,ru:string)=>label(lang,kk,ru);
 await page.route('**/api/config',r=>r.fulfill({json:{...config,features:{...config.features,quiz:true}}}));
 await page.route('**/api/quiz/guest/private-token**',r=>{
  const path=new URL(r.request().url()).pathname;
  if(path.endsWith('/feedback'))return r.fulfill({json:{answer:{questionId:100,type:'mcq',prompt:'Question 1?',view:{options:questions[0].options},given:1,correct:1,credit:1,isCorrect:true,graded:true}}});
  if(path.endsWith('/attempts'))return r.fulfill({json:{attemptId:null,quizId:0,quizTitle:'Guest quiz',mode:'guest',percentage:100,correctCount:1,wrongCount:0,maxScore:1,answers:[]}});
  return r.fulfill({json:{quiz:{...meta,id:0,questionCount:1},questions:questions.slice(0,1)}});
 });
 await onboard(page,lang);await page.goto('/quiz/guest/private-token');
 await page.getByRole('button',{name:t('Ойынды бастау','Начать игру'),exact:true}).click();
 await page.getByRole('radio',{name:'Two',exact:true}).check();
 await page.getByRole('button',{name:t('Жауап беру','Ответить'),exact:true}).click();
 await page.getByRole('button',{name:t('Нәтижені көру','Посмотреть результат'),exact:true}).click();
 await expect(page.getByText('100%',{exact:true})).toBeVisible();
 await expect(page.getByText(t('Қонақ нәтижесі сақталмайды.','Результат гостя не сохраняется.'),{exact:true})).toBeVisible();
 await fits(page);
});
