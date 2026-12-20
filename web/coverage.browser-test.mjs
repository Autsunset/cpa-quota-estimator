import {spawn} from 'node:child_process';
import fs from 'node:fs/promises';
import assert from 'node:assert/strict';

const origin = process.argv[2];
const chromePath = process.argv[3];
const root = process.argv[4];
assert.equal(typeof WebSocket, 'function', 'Node.js 22 or newer is required');
const profile = await fs.mkdtemp(root + '/chrome-');
const chrome = spawn(chromePath, ['--headless=new', '--no-sandbox', '--disable-gpu', '--no-first-run', '--no-default-browser-check', '--remote-debugging-port=0', '--user-data-dir=' + profile, 'about:blank'], {stdio: 'ignore'});
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
let socket;
try {
  let port;
  for (let i=0; i<100; i++) {
    try { port = (await fs.readFile(profile + '/DevToolsActivePort','utf8')).split('\n')[0]; break; } catch {}
    await pause(100);
  }
  assert(port, 'Chrome did not start');
  const pages = await (await fetch('http://127.0.0.1:' + port + '/json/list')).json();
  socket = new WebSocket(pages.find(page => page.type === 'page').webSocketDebuggerUrl);
  await new Promise(resolve => socket.addEventListener('open', resolve, {once:true}));
  let nextID = 0;
  const pending = new Map();
  const errors = [];
  socket.addEventListener('message', event => {
    const message = JSON.parse(event.data);
    if (message.method === 'Runtime.exceptionThrown') errors.push(message.params.exceptionDetails);
    if (message.id && pending.has(message.id)) {
      const {resolve,reject,timer} = pending.get(message.id);
      clearTimeout(timer);
      pending.delete(message.id);
      message.error ? reject(new Error(JSON.stringify(message.error))) : resolve(message.result);
    }
  });
  const send = (method,params={}) => new Promise((resolve,reject) => {
    const id=++nextID;
    const timer=setTimeout(()=>{pending.delete(id);reject(new Error('CDP request timed out: '+method));},5000);
    pending.set(id,{resolve,reject,timer});
    socket.send(JSON.stringify({id,method,params}));
  });
  const evaluate = async expression => {
    const result = await send('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
    return result.result.value;
  };
  const wait = async (expression,label) => {
    for (let i=0;i<150;i++) {
      if (await evaluate(expression)) return;
      await pause(100);
    }
    throw new Error('Timed out: ' + label + '\n' + await evaluate('document.body.innerText.slice(-1600)'));
  };
  const visible = id => evaluate(`!!document.getElementById(${JSON.stringify(id)})?.getClientRects().length`);
  const select = async (id,value) => evaluate(`document.getElementById(${JSON.stringify(id)}).value=${JSON.stringify(value)};document.getElementById(${JSON.stringify(id)}).dispatchEvent(new Event('change',{bubbles:true}));true`);
  const saveMode = async mode => {
    await evaluate("setWorkbenchView('settings', false);true");
    await select('coverageMode', mode);
    await evaluate("document.querySelector('#saveCoverageSettings').click();true");
    await wait(`state.collection_coverage.mode===${JSON.stringify(mode)} && !coverageSaving && $('#coverageSaveStatus').textContent.includes(language==='en'?'saved':'已保存')`, 'save ' + mode);
  };
  const screenshot = async name => {
    const result = await send('Page.captureScreenshot',{format:'png'});
    await fs.writeFile(root + '/' + name + '.png',Buffer.from(result.data,'base64'));
  };
  const checkMixedCalibration = async english => {
    const result = await evaluate(`(() => {
      const previousWeights = weightCardState;
      const data = structuredClone(priceCatalogState);
      const target = data.rows.find(row => row.model === 'gpt-5.6-sol');
      const joint = {source:'joint',calibrated:false,baseline:false,factor:1.8,low:1.4,high:2.2};
      target.adjustment = {...joint};
      target.component_adjustments = {input:{...joint},output:{...joint},
        cache_read:{source:'independent',calibrated:true,factor:1.25,low:1.1,high:1.4},
        cache_write:{source:'prior',calibrated:false,factor:1,low:1,high:1}};
      target.anchor_adjustment = {source:'anchor',calibrated:false};
      target.calculated = {...target.calculated,input:180,cache_read:12.5,output:900};
      target.pooled = {model:target.model,scope:'residual',token_types:['input','output'],applied:true,
        estimate:{source:'joint',identified:true,value:1.8,low:1.4,high:2.2},
        composition:{input:{tokens:1000,mean_share:0.3},cache:{tokens:1000,mean_share:0.6},output:{tokens:10,mean_share:0.1}},
        evidence:{accepted:true,validation_segments:10,prior_mae:0.2,candidate_mae:0.1}};
      renderPricePreview(data);
      const rendered = () => [...$('#pricePreviewRows').children].find(row => row.firstElementChild.textContent.startsWith(target.model));
      const result = {header:rendered().firstElementChild.textContent,
        statuses:['input','cache_read','output'].map(field=>rendered().querySelector('[data-price-field='+field+']').dataset.calibrationStatus),
        values:['input','cache_read','output'].map(field=>rendered().querySelector('[data-price-field='+field+'] b').textContent)};
      renderWeightCard({available:true,reference_model:'gpt-6-astra',models:[{
        model:target.model,input:{source:'joint',value:0.72,low:0.3,high:1.3,prior_locked:true},
        cache:{source:'independent',identified:true,value:0.05,low:0.044,high:0.056},
        output:{source:'joint',value:3.6,low:1.5,high:6.5,prior_locked:true}}],pooled_models:[target.pooled]}, {});
      result.card = $('#weightPooled').textContent;
      target.pooled.applied = false;
      target.pooled.evidence = {accepted:false,reason:'training_scope_changed'};
      target.pooled.diagnostic = {conditional_fisher:8.75,min_fisher:10,within_cycle_share_sd:0.056,min_share_sd:0.05};
      target.adjustment = {source:'prior',calibrated:false,factor:1,low:0.375,high:2.66};
      target.component_adjustments.input = {...target.adjustment};
      target.component_adjustments.output = {...target.adjustment};
      target.calculated.input = 100; target.calculated.output = 500;
      renderPricePreview(data);
      result.candidateHeader = rendered().firstElementChild.textContent;
      result.candidateStatuses = ['input','cache_read','output'].map(field=>rendered().querySelector('[data-price-field='+field+']').dataset.calibrationStatus);
      renderPooledWeights([target.pooled], []);
      result.candidateCard = $('#weightPooled').textContent;
      renderPricePreview(priceCatalogState);
      renderWeightCard(previousWeights?.fit, previousWeights?.backtest);
      return result;
    })()`);
    assert.deepEqual(result.statuses,['joint','calibrated','joint'],'joint allocation does not certify separate input/output rates');
    assert.deepEqual(result.values,['180 credits','12.5 credits','900 credits'],'cache is not multiplied by the joint input/output factor');
    assert(result.header.includes(english?'Mixed calibration':'混合标定') && result.header.includes('1/3') && !result.header.includes('3/3'),'mixed model header states the correct independent count');
    assert(result.header.includes(english?'Input / Output joint multiplier':'输入 / 输出联合倍率'));
    assert(!result.header.includes(english?'Pooled model multiplier':'模型综合倍率'),'a remaining-group multiplier is not presented as a whole-model multiplier');
    assert(result.card.includes(english?'Independent components: Cache':'独立标定项：缓存') && result.card.includes(english?'joint multiplier not applied':'不叠加联合倍率'),'expanded summary preserves independent cache evidence');
    assert.deepEqual(result.candidateStatuses,['prior','calibrated','prior'],'failed group validation leaves priors active');
    assert(result.candidateHeader.includes(english?'pending validation':'待验证') && !result.candidateHeader.includes(english?'Mixed calibration':'混合标定'));
    assert(result.candidateCard.includes(english?'training and current joint groups differ':'训练阶段与当前的联合分组不同'),'scope changes have a precise rejection explanation');
    assert(result.candidateCard.includes(english?'not active':'尚未生效') && !result.candidateCard.includes(english?'Joint calibrated':'联合标定'),'a candidate cannot look like an active joint estimate');
    assert(result.candidateCard.includes('8.75 / 10') && result.candidateCard.includes('5.60% / 5.00%'),'joint rejection shows its actual information and share-variation thresholds');
  };
  const checkInverseAnchor = async english => {
    const result = await evaluate(`(() => {
      const data = structuredClone(priceCatalogState);
      const reference = data.rows.find(item => item.model === 'gpt-5.6-sol');
      const input = {source:'inverse_anchor',calibrated:true,baseline:false,factor:1.7709096,low:1.02,high:3.08};
      reference.adjustment = {...input};
      reference.component_adjustments = {
        input,
        cache_read:{source:'prior',calibrated:false,factor:input.factor,low:0.382,high:8.21},
        output:{source:'prior',calibrated:false,factor:input.factor,low:0.382,high:8.21}
      };
      reference.anchor_adjustment = {source:'independent',calibrated:true};
      reference.calculated = {...reference.calculated,input:177.09096,cache_read:17.7091,output:885.45482};
      reference.observed = true;
      delete reference.pooled;
      const pooled = data.rows.find(item => item.model === 'gpt-6.1-sol');
      pooled.adjustment = {source:'pooled',calibrated:false,baseline:false,factor:1.45,low:0.981,high:2.13};
      pooled.component_adjustments = Object.fromEntries(['input','cache_read','output'].map(field => [field,{...pooled.adjustment}]));
      pooled.pooled = {applied:true,estimate:{source:'pooled',identified:true,value:1.45,low:0.981,high:2.13}};
      renderPricePreview(data);
      const rowFor = model => [...$('#pricePreviewRows').children].find(row => row.firstElementChild.textContent.startsWith(model));
      const row = rowFor(reference.model);
      const result = {
        header:row.firstElementChild.textContent,
        input:row.querySelector('[data-price-field=input]').textContent,
        statuses:['input','cache_read','output'].map(field => row.querySelector('[data-price-field='+field+']').dataset.calibrationStatus),
        values:['input','cache_read','output'].map(field => row.querySelector('[data-price-field='+field+'] b').textContent),
        pooledHeader:rowFor(pooled.model).firstElementChild.textContent,
        pooledStatuses:['input','cache_read','output'].map(field => rowFor(pooled.model).querySelector('[data-price-field='+field+']').dataset.calibrationStatus)
      };
      reference.component_adjustments.cache_read = {source:'independent',calibrated:true,factor:1.6,low:1.4,high:1.8};
      renderPricePreview(data);
      result.partialHeader = rowFor(reference.model).firstElementChild.textContent;
      result.cacheStatus = rowFor(reference.model).querySelector('[data-price-field=cache_read]').dataset.calibrationStatus;
      renderPricePreview(priceCatalogState);
      return result;
    })()`);
    assert.deepEqual(result.statuses,['inverse_anchor','prior','prior'],'inverse-anchor evidence cannot promote cache/output priors');
    assert.deepEqual(result.values,['177.09096 credits','17.7091 credits','885.45482 credits'],'status correction preserves displayed prices');
    assert(result.header.includes(english?'Anchor conversion':'锚定换算'));
    assert(!result.header.includes('1/3'),'inverse input must not be counted as an independently measured component');
    assert(result.input.includes(english?'not independently measured':'非独立实测'));
    assert(result.partialHeader.includes('1/3') && !result.partialHeader.includes('2/3'),'genuine cache evidence is counted without the inverse input');
    assert.equal(result.cacheStatus,'calibrated');
    assert(result.pooledHeader.includes(english?'Preliminary':'初步标定'),'pooled calibration stays distinct from anchor conversion');
    assert.deepEqual(result.pooledStatuses,['pooled','pooled','pooled']);
  };
  await send('Page.enable');
  await send('Runtime.enable');
  await send('Emulation.setDeviceMetricsOverride',{width:1365,height:1100,deviceScaleFactor:1,mobile:false});
  const keyScript = await send('Page.addScriptToEvaluateOnNewDocument',{source:"localStorage.setItem('cqe-persistent-key','local-browser-test');localStorage.setItem('cqe-language-mode','zh-CN');"});
  const slowReportScript = await send('Page.addScriptToEvaluateOnNewDocument', {source: `
    const originalFetch = window.fetch;
    window.fetch = async (...args) => {
      if (String(args[0]).includes('/monthly')) {
        await new Promise(resolve => { window.releaseMonthlyReport = resolve; });
      }
      return originalFetch(...args);
    };
  `});
  await send('Page.navigate',{url:origin});
  await wait("typeof state!=='undefined' && state?.account==='a-mixed' && seriesState && typeof window.releaseMonthlyReport==='function'", 'quota loads before slow monthly report');
  assert.equal(await evaluate("$('#workbench').dataset.loading"), 'false', 'slow reports do not hide quota and charts');
  assert.equal(await visible('used'), true, 'quota is visible while monthly report is pending');
  assert.equal(await evaluate("$('#wbFeedback').dataset.state"), 'loading', 'remaining requests keep an updating indicator');
  assert.equal(await evaluate("$('#monthTokens').textContent"), '—', 'pending report does not show stale account totals');
  await evaluate('window.fetch = originalFetch; window.releaseMonthlyReport(); true');
  await send('Page.removeScriptToEvaluateOnNewDocument', {identifier: slowReportScript.identifier});
  await wait("typeof state!=='undefined' && state?.account==='a-mixed' && seriesState && $('#fullTokens').textContent!=='—' && $('#monthTokens').textContent!=='—'", 'initial data');
  for (const id of ['allowanceMode', 'weeklyAllowanceMode']) {
    assert.match(await evaluate("document.getElementById('" + id + "').textContent"), /80\.00%/);
  }
  assert.equal(await evaluate("$('#cycleRows tr').cells[7].textContent"), '80.00%');
  assert.match(await evaluate("$('#allowanceMode').textContent"), /主额度历史平均缓存命中率 80\.00%/);
  for (const id of ['allowanceRows', 'weeklyAllowanceRows']) {
    const totals = await evaluate("document.getElementById('" + id + "').rows[0].cells[2].firstChild.innerHTML");
    assert.match(totals, /^[\d.,]+[KMB]?<br>[\d.,]+[KMB]?$/);
  }
  await screenshot('workbench-first-desktop');
  assert.equal(await evaluate("$('#coverageMode').value"),'cpa_only');
  assert((await evaluate("$('#coverageExplanation').textContent")).includes('假设全部用量经过 CPA'));
  assert((await evaluate("$('#note').textContent")).includes('2 条用量记录'));
  assert.equal(await evaluate("document.querySelectorAll('input[name=pricingMode]').length"),3);
  assert.equal(await evaluate("document.querySelector('input[name=pricingMode]:checked').value"),'credits');
  assert.equal(await evaluate("$('#pricingTitle').textContent"),'计价口径');
  assert.equal(await evaluate("$('#workbench').dataset.view"),'overview');
  assert.equal(await evaluate("$('#wbAccountList').querySelectorAll('.wb-account-item').length"),3);
  await evaluate("$('#wbAccountSearch').focus();$('#wbAccountSearch').dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown',bubbles:true}));true");
  assert.equal(await evaluate("document.activeElement.classList.contains('wb-account-item')"),true,'account search enters list by keyboard');
  await evaluate("document.querySelector('[data-wb-view=overview]').focus();document.querySelector('[data-wb-view=overview]').dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true}));true");
  assert.equal(await evaluate("$('#workbench').dataset.view"),'usage','arrow key switches tabs');
  await evaluate("document.querySelector('[data-wb-view=overview]').click();true");
  await evaluate("$('#wbAccountList button[title=\"waiting-cpa\"]').click();true");
  await wait("state.account==='waiting-cpa' && !state.latest && $('#wbFeedback').dataset.state==='good'",'real zero-sample account');
  assert.equal(await visible('wbEmpty'),true,'waiting account explains empty state');
  assert.equal(await visible('paceCurve'),false,'waiting account cannot show prior account forecast');
  await screenshot('workbench-waiting-desktop');
  await evaluate("$('#wbAllAccounts').click();true");
  assert.equal(await visible('wbEmpty'),false,'account list does not retain detail empty state');
  await evaluate("$('#wbAccountList button[title=\"a-mixed\"]').click();true");
  await wait("state.account==='a-mixed' && !!state.latest",'return from waiting account');
  await evaluate("$('#wbAccountSearch').value='no-such-account';$('#wbAccountSearch').dispatchEvent(new Event('input',{bubbles:true}));true");
  assert((await evaluate("$('#wbAccountList').textContent")).includes('没有匹配的账号'));
  await evaluate("$('#wbAccountSearch').value='';$('#wbAccountSearch').dispatchEvent(new Event('input',{bubbles:true}));true");
  await evaluate("document.dispatchEvent(new KeyboardEvent('keydown',{key:'k',ctrlKey:true,bubbles:true}));true");
  assert.equal(await evaluate("$('#wbCommand').open"),true,'quick account search opens');
  await evaluate("$('#wbCommandSearch').value='b-cpa';$('#wbCommandSearch').dispatchEvent(new Event('input',{bubbles:true}));true");
  assert.equal(await evaluate("$('#wbCommandList').querySelectorAll('button').length"),1);
  await evaluate("$('#wbCommandList button').click();true");
  await wait("state.account==='b-cpa' && $('#workbench').dataset.view==='overview'",'command account selection');
  await evaluate("$('#wbAccountList button[title=\"a-mixed\"]').click();true");
  await wait("state.account==='a-mixed'",'sidebar account selection');
  await evaluate("history.back();true");
  await wait("state.account==='b-cpa'",'browser back restores previous account');
  await evaluate("history.forward();true");
  await wait("state.account==='a-mixed'",'browser forward restores selected account');
  assert((await evaluate("$('#pricePreviewRows').children.length"))>=6,'price preview has model rows');
  assert.equal(await evaluate("[...$('#pricePreviewRows').children].some(row=>row.firstElementChild.textContent.startsWith('gpt-6.1-sol'))"),true,'GPT-6.1 Sol is visible in price preview');
  assert.deepEqual(await evaluate("(()=>{let row=[...$('#pricePreviewRows').children].find(row=>row.firstElementChild.textContent.startsWith('gpt-6.1-sol'));return ['input','cache_read','output'].map(field=>row.querySelector('[data-price-field='+field+']').dataset.calibrationStatus);})()"),['prior','calibrated','prior'],'only the calibrated component receives that status');
  const priorPriceText = await evaluate("[...$('#pricePreviewRows').children].find(row=>row.firstElementChild.textContent.startsWith('gpt-6.1-sol')).querySelector('[data-price-field=input]').textContent");
  assert(priorPriceText.includes('区间 [') && priorPriceText.includes('未标定'), 'uncalibrated prices retain a visible prior interval');
  assert(!priorPriceText.includes('±0.0%'), 'an uncalibrated price must not claim zero uncertainty');
  const referencePriceStatuses = await evaluate("(()=>{let row=[...$('#pricePreviewRows').children].find(row=>row.firstElementChild.textContent.startsWith('gpt-5.6-sol'));return ['input','cache_read','output'].map(field=>row.querySelector('[data-price-field='+field+']').dataset.calibrationStatus);})()");
  assert.deepEqual(referencePriceStatuses,['baseline','prior','prior'],'the input unit convention does not calibrate reference cache/output rates');
  await checkInverseAnchor(false);
  await checkMixedCalibration(false);
  const observedReference = await evaluate(`(() => {
    const data = structuredClone(priceCatalogState);
    const row = data.rows.find(item => item.model === 'gpt-5.6-sol');
    row.observed = true;
    row.adjustment.baseline = false;
    row.component_adjustments.input.baseline = false;
    renderPricePreview(data);
    const rendered = [...$('#pricePreviewRows').children].find(row => row.firstElementChild.textContent.startsWith('gpt-5.6-sol'));
    const text = rendered.firstElementChild.textContent + rendered.firstElementChild.title + rendered.querySelector('[data-price-field=cache_read]').title;
    renderPricePreview(priceCatalogState);
    return text;
  })()`);
  assert(observedReference.includes('已有样本') && observedReference.includes('切换基准不会删除历史样本'), 'former reference retains explicit sample evidence');
  assert(!observedReference.includes('未积累有效样本'), 'observed but unidentified is not mislabeled as no samples');
  assert.deepEqual(await evaluate("(()=>{let row=[...$('#pricePreviewRows').children].find(row=>row.firstElementChild.textContent.startsWith('gpt-6.1-sol'));return ['input','cache_read','output'].map(field=>row.querySelector('[data-price-field='+field+'] b').textContent);})()"),['50 credits','4 credits','250 credits'],'a cache adjustment leaves input and output at official rates');
  assert.equal(await evaluate("[...$('#pricePreviewRows').children].some(row=>row.firstElementChild.textContent.startsWith('gpt-5.4'))"),false,'retired model hidden from price preview');
  const latestModelPrices = await evaluate(`(() => {
    const rows = [...$('#pricePreviewRows').children];
    return ['gpt-6.3-astra', 'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6-chat-thinking'].map(model => {
      const row = rows.find(item => item.firstElementChild.textContent.startsWith(model));
      return row.querySelector('[data-price-field=input] b')?.textContent || row.lastElementChild.textContent;
    });
  })()`);
  assert.deepEqual(latestModelPrices, ['200 credits', '200 credits', '50 credits', '暂无报价']);
  assert(await evaluate(`['gpt-6-astra','gpt-6.1-sol','gpt-6.2-astra','gpt-6.2-sol','gpt-6.3-astra'].every(model => {
    const row = [...$('#pricePreviewRows').children].find(item => item.firstElementChild.textContent.startsWith(model));
    const cell = row.querySelector('[data-modifier=fast]');
    const included = ['gpt-6-astra','gpt-6.1-sol'].includes(model) ? '2.50' : '2.00';
    return cell.firstChild.textContent === included+'×' && cell.children[0].textContent === '±11.3% · 独立标定'
      && cell.children[1].textContent === '套餐 '+included+'× · 付费 Credits 2.00×';
  })`), 'Fast separates calibrated uncertainty from included and paid rates');
  const ultrafast = await evaluate(`[...$('#pricePreviewRows').children].slice(0,3).map(row=>row.querySelector('[data-modifier=ultrafast]').textContent)`);
  assert.equal(ultrafast[0], '—');
  assert(ultrafast.slice(1).every(text => text.includes('套餐 6.00×') && text.includes('付费 Credits')), 'Ultrafast separates paid and included rates');
  assert(await evaluate(`['gpt-6-astra','gpt-6.1-sol'].every(model => {
    const row = [...$('#pricePreviewRows').children].find(item => item.firstElementChild.textContent.startsWith(model));
    const text = row.querySelector('[data-modifier=ultrafast]').textContent;
    return text.includes('付费 Credits 6.00×') && text.includes('套餐 8.00×');
  })`), 'previous Astra and Sol have their own Ultrafast rates');
  assert(await evaluate("$('#account').getBoundingClientRect().width<=185 && $('#refresh').getBoundingClientRect().height===$('#wbSearchTrigger').getBoundingClientRect().height"),'toolbar control sizes');
  await evaluate("$('#refresh').click();true");
  await wait("$('#toolbarStatus').textContent.includes('已重新读取页面数据')",'refresh feedback');
  assert.equal(await evaluate("document.getElementById('astraMultiplier')===null"),true);
  await evaluate("document.querySelector('[data-wb-view=pricing]').click();true");
  assert.equal(await visible('pricingTitle'),true);
  assert(await evaluate("$('.price-preview-scroll').scrollWidth <= $('.price-preview-scroll').clientWidth + 1"), 'desktop price preview shows all speed tiers');
  assert.equal(await visible('guidedCalibration'),true);
  await evaluate("$('#sync').click();true");
  await wait("$('#toolbarStatus').textContent.includes('已同步 1 个模型价格')",'pricing sync feedback');
  await wait("!document.querySelector('input[name=pricingMode][value=custom]').disabled",'catalog repricing completes');
  await screenshot('workbench-pricing-desktop');
  const pooledRendering = await evaluate(`(() => {
    renderWeightCard({available:true,segment_count:25,lag:2,fitted_at:1800000000,
      fast:{source:'prior',value:2.5,low:0.94,high:6.66,prior_locked:true},
      long_context:{source:'prior',value:1,low:0.38,high:2.66,prior_locked:true},
      fast_long:{source:'provisional',value:2.856,low:1.4,high:5.8,identified:false,data_share:0.2},
      models:[
        {model:'gpt-5.6-sol',input:{source:'anchor',value:1,low:1,high:1,prior_locked:true},cache:{source:'prior',value:0.1,low:0.038,high:0.266,prior_locked:true},output:{source:'prior',value:5,low:1.9,high:13.3,prior_locked:true}},
        {model:'gpt-6-astra',input:{source:'independent',identified:true,value:2.5,low:2,high:3},cache:{source:'prior',value:0.25,low:0.094,high:0.665,prior_locked:true},output:{source:'prior',value:12.5,low:4.7,high:33.3,prior_locked:true}},
        {model:'gpt-6.1-sol',input:{source:'pooled',value:0.5,low:0.19,high:1.33,prior_locked:true}}
      ],
      pooled_models:[{model:'gpt-6.1-sol',estimate:{source:'pooled',value:1.4,low:1.2,high:1.6,identified:true},applied:false,
        evidence:{validation_segments:5,prior_mae:0.2,candidate_mae:0.3,accepted:false},
        composition:{input:{tokens:100,mean_share:0.2},cache:{tokens:1000,mean_share:0.5},output:{tokens:50,mean_share:0.3}}}],
      guidance:[{model:'completed-model',action:'model_contrast',priority:100,completed:true},{model:'gpt-6.1-sol',action:'cache_contrast',priority:2,completed:false}]},{});
    return {pooled:$('#weightPooled').textContent,weights:$('#weightRows').textContent,action:$('#weightAction').textContent,combined:$('#weightCombined').textContent,modifiers:$('#weightSummary').textContent,applied:$('#weightPooled [data-pooled-model]').dataset.applied,reference:$('#weightPooled [data-fit-reference=true]').textContent,independent:$('#weightPooled [data-component-model="gpt-6-astra"]').textContent,duplicates:$('#weightPooled [data-component-model="gpt-6.1-sol"]')!==null};
  })()`);
  assert.equal(pooledRendering.applied,'false');
  assert(pooledRendering.pooled.includes('尚未应用') && pooledRendering.pooled.includes('0.200 → 0.300'), 'failed validation remains visibly inactive');
  assert(pooledRendering.weights.includes('基准约定，非实测标定') && pooledRendering.weights.includes('官方先验'), 'weight sources distinguish conventions and priors');
  assert(pooledRendering.action.includes('gpt-6.1-sol') && pooledRendering.action.includes('缓存') && !pooledRendering.action.includes('completed-model'), 'guidance skips completed work');
  assert(pooledRendering.combined.includes('2.86') && pooledRendering.combined.includes('暂估') && pooledRendering.combined.includes('不代表两个单项'), 'a combined provisional estimate is not presented as independent modifier calibration');
  assert(pooledRendering.modifiers.includes('官方先验'), 'standalone modifiers retain their own prior labels');
  assert(pooledRendering.reference.includes('gpt-5.6-sol') && pooledRendering.reference.includes('0/2') && pooledRendering.reference.includes('输入固定为 1'), 'internal reference is visible in expanded summaries without inventing evidence');
  assert(pooledRendering.independent.includes('1/3') && pooledRendering.independent.includes('单项标定不等于模型综合倍率标定'), 'independent components are also visible outside the detail table');
  assert.equal(pooledRendering.duplicates,false,'pooled models do not also get duplicate component summaries');
  await evaluate("applyLanguage('en');true");
  assert((await evaluate("$('#weightPooled [data-fit-reference=true]').textContent")).includes('Selected calibration reference'),'weight summaries update immediately when the language changes');
  await evaluate("applyLanguage('zh-CN');true");
  await evaluate("$('#weightPooled').scrollIntoView({block:'center'});true");
  await screenshot('pooled-validation-desktop');
  await evaluate('renderWeightCard({},{});true');
  assert.equal(await visible('weightCombined'),false,'clearing a fit also clears its combined-mode estimate');
  assert.equal(await evaluate("$('#weightPooled').childElementCount"),0,'clearing a fit also clears reference and component summaries');
  const selectedReferenceRendering = await evaluate(`(() => {
    renderWeightCard({available:true,reference_model:'gpt-6-astra',models:[
      {model:'gpt-6-astra',input:{source:'anchor',value:1,low:1,high:1,prior_locked:true}},
      {model:'gpt-5.6-sol',input:{source:'pooled',value:0.56,low:0.3,high:1,prior_locked:true}}
    ],pooled_models:[{model:'gpt-5.6-sol',applied:true,estimate:{source:'pooled',value:1.4,low:1.2,high:1.6,identified:true},
      composition:{input:{tokens:100,mean_share:0.5},cache:{tokens:100,mean_share:0.3},output:{tokens:20,mean_share:0.2}}}]},{});
    const data = structuredClone(priceCatalogState);
    data.settings.anchor_model = 'future-anchor';
    data.rows.push({model:'future-anchor',official:{input:200},calculated:{input:200},adjustment:{baseline:true},
      component_adjustments:{input:{source:'anchor',baseline:true,factor:1,low:1,high:1}}});
    renderPricePreview(data);
    const result = {reference:$('#weightPooled [data-fit-reference=true]').dataset.componentModel,
      subtitle:$('#weightReferenceDescription').textContent,solPooled:!!$('#weightPooled [data-pooled-model="gpt-5.6-sol"]'),
      future:[...$('#pricePreviewRows').children].some(row=>row.firstElementChild.textContent.startsWith('future-anchor'))};
    renderPricePreview(priceCatalogState);
    renderWeightCard({}, {});
    return result;
  })()`);
  assert.equal(selectedReferenceRendering.reference,'gpt-6-astra','the selected model, not Sol, owns the input unit');
  assert(selectedReferenceRendering.subtitle.includes('gpt-6-astra') && !selectedReferenceRendering.subtitle.includes('5.6'),'weight units follow reference metadata');
  assert(selectedReferenceRendering.solPooled,'former reference is displayed as an ordinary pooled target');
  assert(selectedReferenceRendering.future,'future selected models are not hidden by the common-model allowlist');
  await evaluate("document.querySelector('input[name=pricingMode][value=custom]').click();true");
  assert.equal(await visible('customPriceEditor'),true);
  assert((await evaluate("$('#customPriceRows').children.length"))>=6,'custom editor has model rows');
  assert.equal(await evaluate(`(() => {
    const input = $('#customPriceRows input[aria-label="gpt-6.2-sol ultrafast_multiplier"]');
    input.value = '4.25';
    input.dispatchEvent(new Event('input'));
    return customDraftPrices['gpt-6.2-sol'].ultrafast_multiplier;
  })()`), 4.25);
  await evaluate("pricingSettingsDirty=false;document.querySelector('input[name=pricingMode][value=credits]').click();pricingSettingsDirty=false;renderPricingSettings(state.config,priceCatalogState);true");
  await evaluate("document.querySelector('[data-wb-view=overview]').click();true");
  const originalTokens = await evaluate("$('#tokens').textContent");
  const originalQuota = await evaluate("$('#used').textContent");
  const originalCapacity = await evaluate("$('#fullTokens').textContent");
  assert(await visible('fullTokens'));
  await screenshot('coverage-default-desktop');
  await evaluate("$('#wbAllAccounts').click();true");
  assert.equal(await visible('overviewRows'),true,'full account comparison opens');
  await screenshot('workbench-accounts-desktop');
  await evaluate("document.querySelector('#overviewRows tr.sampled').click();true");
  assert.equal(await evaluate("$('#workbench').dataset.view"),'overview');
  await evaluate("document.querySelector('[data-wb-view=history]').click();true");
  await evaluate("$('#showSpark').checked=true;$('#showSpark').dispatchEvent(new Event('change',{bubbles:true}));true");
  await wait("seriesState?.spark_weekly_quota && document.getElementById('sparkWeeklyFullTokens')", 'Spark scopes');
  await screenshot('workbench-history-desktop');
  await saveMode('mixed');
  await evaluate("setWorkbenchView('history', false);true");
  for (const id of ['capacityCurve','weeklyFullTokens','weeklyAllowanceRows','sparkFullTokens','sparkWeeklyFullTokens','monthCapacity','weeklyMonthCapacity','sparkMonthCapacity','sparkWeeklyMonthCapacity']) {
    assert.equal(await visible(id),false, id + ' should be hidden in mixed mode');
  }
  for (const id of ['weeklyUsed','sparkUsed','sparkWeeklyUsed','monthTokens']) {
    assert.equal(await visible(id),true,id + ' observations should remain visible');
  }
  await evaluate("setWorkbenchView('usage', false);true");
  assert.equal(await visible('allowanceRows'),false);
  await evaluate("setWorkbenchView('overview', false);true");
  assert.equal(await visible('fullTokens'),false);
  for (const id of ['tokens','used','paceCurve']) assert.equal(await visible(id),true,id + ' observation visible');
  assert.equal(await evaluate("$('#tokens').textContent"),originalTokens);
  assert.equal(await evaluate("$('#used').textContent"),originalQuota);
  assert((await evaluate("$('#coverageSampleQuality').textContent")).includes('高'));
  assert.equal(await evaluate("seriesState.estimate.confidence"),'unavailable');
  await screenshot('coverage-mixed-desktop');
  await select('account','b-cpa');
  await wait("state.account==='b-cpa' && seriesState.account==='b-cpa' && !document.body.classList.contains('collection-limited')",'unaffected account');
  assert.equal(await evaluate("$('#coverageMode').value"),'cpa_only');
  assert(await visible('fullTokens'));
  const previousTimeOrigin = await evaluate('performance.timeOrigin');
  await send('Page.reload');
  await wait("typeof state!=='undefined' && performance.timeOrigin!=="+previousTimeOrigin+" && state?.account==='b-cpa' && seriesState",'selected account persists across reload');
  await evaluate("$('#wbAccountList button[title=\"a-mixed\"]').click();true");
  await wait("state.account==='a-mixed' && document.body.classList.contains('collection-limited')",'persisted mixed mode');
  assert.equal(await evaluate("$('#coverageMode').value"),'mixed');
  await saveMode('unknown');
  assert.equal(await evaluate('seriesState.estimate.unavailable_reason'),'usage_coverage_unknown');
  await send('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true});
  await evaluate("setWorkbenchView('accounts', false);true");
  assert.equal(await visible('wbSidebar'),true,'mobile account list');
  await screenshot('workbench-mobile-accounts');
  await evaluate("$('#wbAccountList button[title=\"b-cpa\"]').click();true");
  await wait("state.account==='b-cpa' && $('#workbench').dataset.view==='overview'",'mobile detail');
  assert(await evaluate("document.documentElement.scrollWidth<=innerWidth+1"),'mobile detail does not overflow');
  await screenshot('workbench-mobile-overview');
  await evaluate("$('#wbBack').click();true");
  assert.equal(await visible('wbSidebar'),true,'mobile back to accounts');
  await evaluate("$('#wbAccountList button[title=\"a-mixed\"]').click();true");
  await wait("state.account==='a-mixed'",'mobile return to sampled account');
  await evaluate("setWorkbenchView('settings', false);true");
  await evaluate("$('#coverageTitle').scrollIntoView({block:'start'});true");
  assert(await evaluate("[...document.querySelectorAll('.collection-controls select,.collection-controls button')].every(el=>{let r=el.getBoundingClientRect();return r.left>=0 && r.right<=innerWidth;})"),'mobile controls overflow');
  await screenshot('coverage-unknown-mobile');
  await select('language','en');
  await wait("document.documentElement.lang==='en' && $('#coverageExplanation').textContent.startsWith('Coverage unknown')",'English coverage strings');
  assert.equal(await evaluate("$('#pricingTitle').textContent"),'Pricing basis');
  assert.equal(await evaluate("document.querySelector('.price-preview h2').textContent"),'Price table');
  assert.equal(await evaluate("document.querySelector('.pricing-choice small').textContent.startsWith('Estimate from API rates')"),true);
  await checkInverseAnchor(true);
  await checkMixedCalibration(true);
  assert.equal(await evaluate("state.collection_coverage.mode"), 'unknown');
  await screenshot('coverage-unknown-mobile-en');
  await saveMode('cpa_only');
  assert.equal(await evaluate("$('#fullTokens').textContent"),originalCapacity);
  await evaluate("setWorkbenchView('overview', false);true");
  assert(await visible('fullTokens'));
  await send('Emulation.setDeviceMetricsOverride',{width:1365,height:1100,deviceScaleFactor:1,mobile:false});
  await evaluate("window.scrollTo(0,0);true");
  await screenshot('workbench-overview-en-doc');
  await fetch(origin + '/test/fail-refresh');
  await select('coverageMode','mixed');
  await evaluate("$('#saveCoverageSettings').click();true");
  await wait("!coverageSaving && $('#coverageSaveStatus').textContent.includes('data refresh failed')", 'saved setting with failed refresh');
  assert.equal(await evaluate('state.collection_coverage.mode'), 'mixed');
  await evaluate("setWorkbenchView('overview', false);true");
  assert.equal(await visible('fullTokens'),false);
  await evaluate("$('#resetRange').click();true");
  assert.equal(await visible('capacityCurve'),false,'cached chart must stay hidden after failed refresh');
  await evaluate("$('#refresh').click();true");
  await wait("seriesState.collection_coverage.mode==='mixed' && $('#coverageSaveStatus').textContent==='Account collection coverage saved'", 'refresh recovery');
  await saveMode('cpa_only');
  await fetch(origin + '/test/fail-write');
  await select('coverageMode','mixed');
  await evaluate("$('#saveCoverageSettings').click();true");
  await wait("!coverageSaving && $('#coverageSaveStatus').textContent.includes('injected save failure')",'failed save');
  assert.equal(await evaluate('state.collection_coverage.mode'),'cpa_only');
  await evaluate("setWorkbenchView('overview', false);true");
  assert(await visible('fullTokens'));
  await evaluate("setWorkbenchView('settings', false);true");
  await evaluate("$('#saveCoverageSettings').click();true");
  await wait("!coverageSaving && state.collection_coverage.mode==='mixed'",'retry save');
  await fetch(origin + '/test/delay-read');
  await evaluate("$('#refresh').click();true");
  assert.equal(await evaluate("$('#wbFeedback').dataset.state"),'loading','refresh exposes loading state');
  await select('account','b-cpa');
  await wait("state.account==='b-cpa' && seriesState.account==='b-cpa'",'account switch during read');
  await pause(600);
  assert.equal(await evaluate('state.account'),'b-cpa');
  assert.equal(await evaluate("$('#coverageMode').value"),'cpa_only');
  await evaluate("setWorkbenchView('pricing', false);true");
  await evaluate("renderPricingTask({status:'running',progress:{stage:'fitting',fits_done:3,fits_total:12}});true");
  assert.equal(await evaluate("$('#wbStateText').textContent"),'Refitting pricing reference · 25%');
  assert.equal(await evaluate("$('#pricingTaskBar').style.width"),'25%');
  assert.ok((await evaluate("$('#pricingTaskText').textContent")).includes('3/12'));
  await select('language','zh-CN');
  await evaluate("renderPricingTask({status:'running',progress:{stage:'fitting',fits_done:3,fits_total:12}});true");
  assert.equal(await evaluate("$('#wbStateText').textContent"),'正在重新拟合计价基准 · 25%');
  await select('language','en');
  await evaluate("renderPricingTask(null);true");
  await evaluate("$('#savePricingSettings').click();true");
  await wait("!$('#pricingTaskProgress').hidden",'background pricing task visible');
  await wait("$('#pricingTaskText').textContent.includes('Recalculation complete')",'background pricing task complete');
  await wait("!$('#savePricingSettings').disabled", 'pricing controls enabled after reload');
  await fetch(origin + '/test/fail-refresh');
  await evaluate("$('#refresh').click();true");
  await wait("$('#wbFeedback').dataset.state==='error' && !$('#wbRetry').hidden",'read error state');
  await evaluate("$('#wbRetry').click();true");
  await wait("$('#wbFeedback').dataset.state==='good'",'error retry');
  await send('Network.enable');
  await send('Network.emulateNetworkConditions',{offline:true,latency:0,downloadThroughput:0,uploadThroughput:0});
  await evaluate("$('#refresh').click();true");
  await wait("$('#wbFeedback').dataset.state==='offline'",'offline state');
  await send('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true});
  await evaluate("setWorkbenchView('accounts', false);true");
  assert.equal(await visible('wbSidebarError'),true,'mobile account list shows offline feedback');
  assert(await evaluate("$('#refresh').getBoundingClientRect().width===44 && !!$('#refresh').getAttribute('aria-label')"),'mobile reload control remains compact and named');
  await screenshot('workbench-mobile-offline');
  await send('Network.emulateNetworkConditions',{offline:false,latency:0,downloadThroughput:-1,uploadThroughput:-1});
  await wait("$('#wbFeedback').dataset.state==='good'",'online recovery');
  await evaluate("setWorkbenchView('overview', false);true");
  await evaluate("renderWorkbenchAccounts([], '');renderWorkbenchSummary({account:'empty-account',latest:null});true");
  assert((await evaluate("$('#wbAccountList').textContent")).includes('No accounts yet'));
  assert.equal(await visible('wbEmpty'),true,'empty state');
  await evaluate("load();true");
  await wait("$('#wbFeedback').dataset.state==='good' && document.querySelectorAll('#wbAccountList button').length===3",'empty state recovery');
  for (const width of [320,768,1024]) {
    await send('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:width<761});
    await evaluate("setWorkbenchView('overview', false);true");
    assert(await evaluate("document.documentElement.scrollWidth<=innerWidth+1"),width+'px layout does not overflow');
  }
  await send('Emulation.setDeviceMetricsOverride',{width:1365,height:1100,deviceScaleFactor:1,mobile:false});
  await send('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:'dark'}]});
  assert.equal(await evaluate("getComputedStyle(document.body).backgroundColor"),'rgb(20, 27, 27)');
  await wait("getComputedStyle($('#wbSearchTrigger')).backgroundColor==='rgb(34, 45, 43)' && getComputedStyle($('#wbAccountList .is-selected')).backgroundColor==='rgb(36, 59, 50)'",'dark controls');
  assert.deepEqual(JSON.parse(await evaluate("JSON.stringify([...document.querySelectorAll('body *')].filter(e=>e.children.length===0&&e.getClientRects().length&&/[\u3400-\u9fff]/.test(e.textContent)).map(e=>e.textContent.trim()))")),[],'English pricing view has no untranslated labels');
  await screenshot('workbench-dark-desktop');
  await send('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:'dark'},{name:'prefers-reduced-motion',value:'reduce'}]});
  assert.equal(await evaluate("getComputedStyle($('#wbQuotaFill')).transitionProperty.includes('transform')"),false,'reduced motion removes quota movement');
  await send('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:'light'},{name:'prefers-reduced-motion',value:'no-preference'}]});
  await evaluate("setWorkbenchView('overview', false);true");
  await wait("getComputedStyle($('#wbSearchTrigger')).backgroundColor==='rgb(251, 252, 250)'",'light theme settled');
  await screenshot('workbench-overview-en');
  for (const width of [320,375,390,430,768]) {
    await send('Emulation.setDeviceMetricsOverride',{width,height:844,deviceScaleFactor:1,mobile:width<761});
    for (const view of ['overview','usage','pricing','history','settings']) {
      await evaluate(`setWorkbenchView('${view}', false);window.scrollTo(0,0);true`);
      await pause(160);
      assert.equal(await evaluate('innerWidth'),width,'viewport is not enlarged by overflowing content');
      assert(await evaluate('document.documentElement.scrollWidth<=innerWidth+1'),width+'px '+view+' fits screen');
      if (width<761) assert(await evaluate("[...$('#wbTabs').children].every(el=>{let r=el.getBoundingClientRect();return r.left>=0&&r.right<=innerWidth&&r.height>=44;})"),'all phone tabs are visible and touch sized');
      if (width<761 && view==='pricing') {
        assert(await evaluate("$('#pricePreviewRows').closest('table').scrollWidth<= $('#pricePreviewRows').closest('table').clientWidth+1"),'price cards do not need horizontal scrolling');
        assert(await evaluate("[...$('#pricePreviewRows tr:first-child').cells].slice(1).every(cell=>cell.dataset.label.length>0)"),'price cards have field labels');
      }
      if (width<761 && view==='overview') {
        assert(await evaluate("$('#paceCurve svg').viewBox.baseVal.width <= $('#paceCurve').clientWidth+1"),'pace chart uses available width');
        assert(await evaluate("$('#paceCurve svg text').getBoundingClientRect().height>=9"),'mobile chart labels remain readable');
      }
    }
    if (width===390) {
      await evaluate("setWorkbenchView('overview', false);window.scrollTo(0,0);true");
      await pause(160);
      await screenshot('mobile-overview-readable');
      const tab = await evaluate("(()=>{let el=$('[data-wb-view=pricing]'),r=el.getBoundingClientRect();return {x:r.left+r.width/2,y:r.top+r.height/2};})()");
      await send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[tab]});
      await send('Input.dispatchTouchEvent',{type:'touchEnd',touchPoints:[]});
      await wait("$('#workbench').dataset.view==='pricing'",'touch opens pricing tab');
      await screenshot('mobile-pricing-cards');
      await evaluate("$('#pricePreviewRows').scrollIntoView({block:'start'});true");
      await screenshot('mobile-price-details');
    }
  }
  await send('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true});
  await send('Page.navigate',{url:origin+'/mobile-host'});
  await wait("document.querySelector('iframe')?.contentWindow.eval(\"typeof state!=='undefined' && state?.account && $('#workbench').dataset.loading!=='true'\")",'embedded phone loads account');
  assert.equal(await evaluate("document.querySelector('iframe').contentWindow.eval(\"$('#workbench').dataset.view\")"),'overview','embedded phone opens account overview directly');
  assert(await evaluate("document.querySelector('iframe').contentDocument.documentElement.scrollWidth<=390"),'embedded phone fits iframe');
  await screenshot('mobile-embedded-overview');
  await send('Emulation.setDeviceMetricsOverride',{width:1365,height:1100,deviceScaleFactor:1,mobile:false});
  await send('Page.navigate',{url:origin});
  await wait("typeof state!=='undefined' && state?.account && $('#wbFeedback').dataset.state==='good'",'return from embedded phone');
  await select('language','en');
  await wait("document.documentElement.lang==='en'",'restore English after embedded navigation');
  await send('Page.removeScriptToEvaluateOnNewDocument',{identifier:keyScript.identifier});
  await evaluate("localStorage.removeItem('cqe-persistent-key');sessionStorage.removeItem('cqe-key');localStorage.removeItem('cli-proxy-auth');localStorage.removeItem('managementKey');true");
  await send('Page.reload');
  await wait("document.getElementById('login')?.classList.contains('show')",'login state');
  await screenshot('workbench-login-en');
  assert.equal(await evaluate("document.querySelector('label[for=key]')?.textContent"),'Management Key');
  await evaluate("$('#key').value='local-browser-test';$('#loginBtn').click();true");
  await wait("state?.account && !$('#login').classList.contains('show')",'login completion');
  assert.equal(errors.length,0,JSON.stringify(errors));
  console.log(JSON.stringify({workbenchNavigation:true,search:true,command:true,loading:true,empty:true,error:true,offline:true,dark:true,reducedMotion:true,login:true,defaultAssumption:true,mixedAndUnknown:true,independentScopes:true,persistence:true,accountIsolation:true,failedSaveRetry:true,failedRefreshProtection:true,staleReadProtection:true,mobile:true,english:true,pricingTask:true,javascriptErrors:errors.length}));
} finally {
  socket?.close();
  await new Promise(resolve => {
    if (chrome.exitCode !== null) return resolve();
    const timer=setTimeout(()=>chrome.kill('SIGKILL'),3000);
    chrome.once('exit',()=>{clearTimeout(timer);resolve();});
    chrome.kill('SIGTERM');
  });
}
