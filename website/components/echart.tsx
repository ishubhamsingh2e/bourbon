'use client';

import { useEffect, useRef } from 'react';
import * as echarts from 'echarts';
import type { ECElementEvent, EChartsOption } from 'echarts';

interface EChartProps {
  option: EChartsOption;
  className?: string;
  height?: number | string;
  ariaLabel?: string;
  onItemClick?: (params: ECElementEvent) => void;
}

export function EChart({
  option,
  className,
  height = 360,
  ariaLabel,
  onItemClick,
}: EChartProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const chartRef = useRef<echarts.ECharts | null>(null);
  const clickHandlerRef = useRef(onItemClick);

  useEffect(() => {
    clickHandlerRef.current = onItemClick;
  }, [onItemClick]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const instance = echarts.init(el, undefined, { renderer: 'canvas' });
    chartRef.current = instance;

    const handleClick = (params: ECElementEvent) => {
      clickHandlerRef.current?.(params);
    };
    instance.on('click', handleClick);

    const observer = new ResizeObserver(() => {
      instance.resize();
    });
    observer.observe(el);

    return () => {
      observer.disconnect();
      instance.off('click', handleClick);
      instance.dispose();
      chartRef.current = null;
    };
  }, []);

  useEffect(() => {
    chartRef.current?.setOption(option, { notMerge: true, lazyUpdate: false });
  }, [option]);

  return (
    <div
      ref={containerRef}
      role="img"
      aria-label={ariaLabel}
      className={className}
      style={{
        width: '100%',
        height: typeof height === 'number' ? `${height}px` : height,
      }}
    />
  );
}
